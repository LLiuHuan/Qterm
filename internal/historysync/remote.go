package historysync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type fieldStamp struct {
	HLC     uint64            `json:"hlc"`
	Origin  string            `json:"origin"`
	Seq     uint64            `json:"seq"`
	Version map[string]uint64 `json:"version"`
}

type opPlaintext struct {
	Version int                   `json:"version"`
	ID      string                `json:"id"`
	Deleted bool                  `json:"deleted,omitempty"`
	Record  *record               `json:"record,omitempty"`
	Stamps  map[string]fieldStamp `json:"stamps,omitempty"`
}

type opEnvelope struct {
	Format     string            `json:"format"`
	Epoch      string            `json:"epoch"`
	Origin     string            `json:"origin"`
	Seq        uint64            `json:"seq"`
	HLC        uint64            `json:"hlc"`
	Record     string            `json:"record"`
	Deleted    bool              `json:"deleted,omitempty"`
	Version    map[string]uint64 `json:"version"`
	Nonce      string            `json:"nonce"`
	Ciphertext string            `json:"ciphertext"`
}

func recordTag(recordID string) string {
	sum := sha256.Sum256([]byte("qterm-history-record/v1\x00" + recordID))
	return hex.EncodeToString(sum[:])
}

func isLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validVersion(v map[string]uint64) bool {
	if len(v) == 0 || len(v) > 1024 {
		return false
	}
	for origin, value := range v {
		if !isLowerHex(origin, 16) || value == 0 {
			return false
		}
	}
	return true
}

func canonicalVersion(v map[string]uint64) string {
	keys := make([]string, 0, len(v))
	for key := range v {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, key := range keys {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(strconv.FormatUint(v[key], 10))
	}
	return b.String()
}

func opObjectKey(origin string, seq uint64) string {
	return fmt.Sprintf("%s%s-%012d%s", historyRemoteKeyPrefix, origin, seq, historyRemoteKeySuffix)
}

func parseHistoryObjectKey(key string) (origin string, seq uint64, ok bool) {
	if !strings.HasPrefix(key, historyRemoteKeyPrefix) || !strings.HasSuffix(key, historyRemoteKeySuffix) {
		return "", 0, false
	}
	middle := strings.TrimSuffix(strings.TrimPrefix(key, historyRemoteKeyPrefix), historyRemoteKeySuffix)
	if len(middle) != 16+1+12 || middle[16] != '-' {
		return "", 0, false
	}
	origin = middle[:16]
	if !isLowerHex(origin, 16) {
		return "", 0, false
	}
	seqStr := middle[17:]
	for i := 0; i < len(seqStr); i++ {
		if seqStr[i] < '0' || seqStr[i] > '9' {
			return "", 0, false
		}
	}
	parsed, err := strconv.ParseUint(seqStr, 10, 64)
	if err != nil || parsed == 0 {
		return "", 0, false
	}
	return origin, parsed, true
}

func deriveHistoryRecordKey(epochKey []byte, epochID, tag string) ([]byte, error) {
	if len(epochKey) != 32 || epochID == "" {
		return nil, ErrKeyUnavailable
	}
	key, err := hkdf.Key(sha256.New, epochKey, []byte(epochID), "qterm/history/v1/record/"+tag, 32)
	if err != nil {
		return nil, ErrIntegrity
	}
	return key, nil
}

func opAAD(env opEnvelope) []byte {
	deleted := "0"
	if env.Deleted {
		deleted = "1"
	}
	parts := []string{
		"qterm-history-op/v1",
		env.Format,
		env.Epoch,
		env.Origin,
		strconv.FormatUint(env.Seq, 10),
		strconv.FormatUint(env.HLC, 10),
		env.Record,
		deleted,
		canonicalVersion(env.Version),
	}
	return []byte(strings.Join(parts, "\x00"))
}

func validateOpEnvelope(env opEnvelope) error {
	if env.Format != opFormat {
		return ErrIntegrity
	}
	if !validEpochIDString(env.Epoch) {
		return ErrIntegrity
	}
	if !isLowerHex(env.Origin, 16) || env.Seq == 0 || env.HLC == 0 {
		return ErrIntegrity
	}
	if !isLowerHex(env.Record, 64) {
		return ErrIntegrity
	}
	if !validVersion(env.Version) {
		return ErrIntegrity
	}
	if _, ok := env.Version[env.Origin]; !ok {
		return ErrIntegrity
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != 12 {
		return ErrIntegrity
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil || len(ct) < 16 {
		return ErrIntegrity
	}
	return nil
}

func validEpochIDString(value string) bool {
	if len(value) != 22 || value[0] != 'e' || value[1] != '-' || value[15] != '-' {
		return false
	}
	for i := 2; i < 15; i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return isLowerHex(value[16:], 6)
}

func validatePlaintext(env opEnvelope, pt opPlaintext) error {
	if pt.Version != 1 || !validRecordID(pt.ID) || recordTag(pt.ID) != env.Record {
		return ErrIntegrity
	}
	if pt.Deleted != env.Deleted {
		return ErrIntegrity
	}
	if env.Deleted {
		if pt.Record != nil || len(pt.Stamps) != 0 {
			return ErrIntegrity
		}
		return nil
	}
	if pt.Record == nil || pt.Record.ID != pt.ID || len(pt.Stamps) != len(historyFieldNames) {
		return ErrIntegrity
	}
	if err := validateRecord(*pt.Record); err != nil {
		return ErrIntegrity
	}
	for _, field := range historyFieldNames {
		stamp, ok := pt.Stamps[field]
		if !ok {
			return ErrIntegrity
		}
		if stamp.HLC == 0 || !isLowerHex(stamp.Origin, 16) || stamp.Seq == 0 || !validVersion(stamp.Version) {
			return ErrIntegrity
		}
		if _, ok := stamp.Version[stamp.Origin]; !ok {
			return ErrIntegrity
		}
		if !vvCovers(env.Version, stamp.Version) {

			return ErrIntegrity
		}
	}
	return nil
}

func sealHistoryOp(epochKey []byte, env *opEnvelope, pt opPlaintext) error {
	if env == nil {
		return ErrInvalidInput
	}
	env.Format = opFormat
	if !validEpochIDString(env.Epoch) || !isLowerHex(env.Origin, 16) || env.Seq == 0 || env.HLC == 0 || !validVersion(env.Version) {
		return ErrInvalidInput
	}
	env.Record = recordTag(pt.ID)
	env.Deleted = pt.Deleted
	if err := validatePlaintext(*env, pt); err != nil {
		return err
	}
	raw, err := json.Marshal(pt)
	if err != nil {
		return ErrInvalidInput
	}
	key, err := deriveHistoryRecordKey(epochKey, env.Epoch, env.Record)
	if err != nil {
		return err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return ErrKeyUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ErrKeyUnavailable
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ErrKeyUnavailable
	}
	ct := gcm.Seal(nil, nonce, raw, opAAD(*env))
	clear(raw)
	env.Nonce = base64.StdEncoding.EncodeToString(nonce)
	env.Ciphertext = base64.StdEncoding.EncodeToString(ct)
	return nil
}

func encodeHistoryOp(env opEnvelope) ([]byte, error) {
	if err := validateOpEnvelope(env); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, ErrInvalidInput
	}
	if len(raw) > HistoryObjectSizeLimit {
		return nil, ErrInvalidRecord
	}
	return raw, nil
}

func decodeHistoryOp(key string, raw []byte, keyring map[string][]byte) (opEnvelope, opPlaintext, error) {
	var env opEnvelope
	var pt opPlaintext
	if len(raw) == 0 || len(raw) > HistoryObjectSizeLimit {
		return env, pt, ErrIntegrity
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return env, pt, ErrIntegrity
	}
	if err := validateOpEnvelope(env); err != nil {
		return env, pt, err
	}
	origin, seq, ok := parseHistoryObjectKey(key)
	if !ok || origin != env.Origin || seq != env.Seq {
		return env, pt, ErrIntegrity
	}
	epochKey, ok := keyring[env.Epoch]
	if !ok || len(epochKey) != 32 {
		return env, pt, ErrKeyUnavailable
	}
	recordKey, err := deriveHistoryRecordKey(epochKey, env.Epoch, env.Record)
	if err != nil {
		return env, pt, err
	}
	defer clear(recordKey)
	block, err := aes.NewCipher(recordKey)
	if err != nil {
		return env, pt, ErrKeyUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return env, pt, ErrKeyUnavailable
	}
	nonce, _ := base64.StdEncoding.DecodeString(env.Nonce)
	ct, _ := base64.StdEncoding.DecodeString(env.Ciphertext)
	rawPt, err := gcm.Open(nil, nonce, ct, opAAD(env))
	if err != nil {
		return env, pt, ErrIntegrity
	}
	defer clear(rawPt)
	if err := json.Unmarshal(rawPt, &pt); err != nil {
		return env, pt, ErrIntegrity
	}
	if err := validatePlaintext(env, pt); err != nil {
		return env, pt, err
	}
	return env, pt, nil
}

func cloneVV(v map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(v))
	for key, value := range v {
		out[key] = value
	}
	return out
}

func vvUnion(a, b map[string]uint64) map[string]uint64 {
	out := cloneVV(a)
	for key, value := range b {
		if value > out[key] {
			out[key] = value
		}
	}
	return out
}

func vvCovers(a, b map[string]uint64) bool {
	if len(b) == 0 {
		return len(a) > 0
	}
	for key, value := range b {
		if a[key] < value {
			return false
		}
	}
	return true
}

func vvDominates(a, b map[string]uint64) bool {
	if len(a) == 0 {
		return false
	}
	for key, value := range b {
		if a[key] < value {
			return false
		}
	}
	strict := len(a) > len(b)
	for key, value := range a {
		if b[key] < value {
			strict = true
			break
		}
	}
	return strict
}

func vvEqual(a, b map[string]uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func vvAtLeast(a, b map[string]uint64) bool {
	for key, value := range b {
		if a[key] < value {
			return false
		}
	}
	return true
}

func nextVersion(v map[string]uint64, origin string) map[string]uint64 {
	out := cloneVV(v)
	out[origin] = out[origin] + 1
	return out
}

func compareStamp(a, b fieldStamp) int {
	if a.HLC != b.HLC {
		if a.HLC < b.HLC {
			return -1
		}
		return 1
	}
	if a.Origin != b.Origin {
		if a.Origin < b.Origin {
			return -1
		}
		return 1
	}
	if a.Seq != b.Seq {
		if a.Seq < b.Seq {
			return -1
		}
		return 1
	}
	return 0
}

func validStoredFieldName(name string) bool {
	for _, candidate := range historyFieldNames {
		if candidate == name {
			return true
		}
	}
	return false
}

func validStamps(stamps map[string]fieldStamp) bool {
	if len(stamps) != len(historyFieldNames) {
		return false
	}
	for _, field := range historyFieldNames {
		stamp, ok := stamps[field]
		if !ok {
			return false
		}
		if stamp.HLC == 0 || !isLowerHex(stamp.Origin, 16) || stamp.Seq == 0 || !validVersion(stamp.Version) {
			return false
		}
		if _, ok := stamp.Version[stamp.Origin]; !ok {
			return false
		}
	}
	return true
}

func validateStoreRecord(rec record, stamps map[string]fieldStamp) error {
	if err := validateRecord(rec); err != nil {
		return err
	}
	if !validStamps(stamps) {
		return ErrIntegrity
	}
	return nil
}

func cloneFields(fields map[string]string) map[string]string {
	out := make(map[string]string, len(fields))
	for key, value := range fields {
		out[key] = value
	}
	return out
}

func cloneStamps(stamps map[string]fieldStamp) map[string]fieldStamp {
	out := make(map[string]fieldStamp, len(stamps))
	for key, value := range stamps {
		out[key] = fieldStamp{HLC: value.HLC, Origin: value.Origin, Seq: value.Seq, Version: cloneVV(value.Version)}
	}
	return out
}

var _ = errors.Is
var _ = utf8.ValidString
