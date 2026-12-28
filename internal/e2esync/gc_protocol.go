package e2esync

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	gcPrefix         = "qt-syncgc-"
	gcAttestFormat   = "qterm-sync-gc-attest/v1"
	gcManifestFormat = "qterm-sync-gc-manifest/v1"
	gcCommitFormat   = "qterm-sync-gc-commit/v1"
	gcChunkFormat    = "qterm-sync-gc-chunk/v1"
	gcSnapshotFormat = "qterm-sync-gc-snapshot/v1"

	gcAttestSignDomain   = gcAttestFormat + "\x00"
	gcManifestSignDomain = gcManifestFormat + "\x00"
	gcCommitSignDomain   = gcCommitFormat + "\x00"
	gcChunkAADDomain     = gcChunkFormat + "\x00"

	gcSnapshotKeyInfo      = "qterm/sync/v1/gc-snapshot"
	gcStateMetaKey         = "gc_state"
	gcPersistedStateFormat = "qterm-sync-gc-local/v1"

	gcChunkPlainBytes      = 512 << 10
	gcMaxChunks            = 128
	gcMaxSnapshotBytes     = 64 << 20
	gcMaxManifestBytes     = 8 << 20
	gcMaxAttestBytes       = 32 << 10
	gcMaxCommitBytes       = 256 << 10
	gcMaxGCChunkRawBytes   = 1 << 20
	gcMaxGCValueJSONBytes  = 256 << 10
	gcDefaultTombstoneDays = 90
	gcSeqLimit             = uint64(1_000_000_000_000)
)

var (
	defaultGCTombstoneRetention = time.Duration(gcDefaultTombstoneDays) * 24 * time.Hour
	maxGCTombstoneRetention     = 10 * 365 * 24 * time.Hour
)

type GCConfig struct {
	Enabled                bool
	TombstoneRetentionDays int
}

func WithGC(cfg *GCConfig) Option {
	return func(m *Manager) {
		if cfg == nil {
			m.gcEnabled = false
			return
		}
		m.gcEnabled = cfg.Enabled
		m.gcTombstoneRetention = defaultGCTombstoneRetention
		if cfg.TombstoneRetentionDays > 0 {
			days := cfg.TombstoneRetentionDays
			if maxDays := int(maxGCTombstoneRetention / (24 * time.Hour)); days > maxDays {
				days = maxDays
			}
			m.gcTombstoneRetention = time.Duration(days) * 24 * time.Hour
		}
	}
}

type gcActiveMember struct {
	DeviceID     string `json:"deviceId"`
	DeviceDigest string `json:"deviceDigest"`
}

type gcManifestChunk struct {
	Index  int    `json:"index"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

type gcManifestTombstone struct {
	RecordHash  string `json:"recordHash"`
	VVDigest    string `json:"vvDigest"`
	FirstSeenAt string `json:"firstSeenAt"`
}

type gcManifest struct {
	Format        string                `json:"format"`
	Generation    uint64                `json:"generation"`
	CheckpointID  string                `json:"checkpointId"`
	PrevDigest    string                `json:"prevDigest"`
	Leader        string                `json:"leader"`
	Epoch         string                `json:"epoch"`
	Cut           map[string]uint64     `json:"cut"`
	Active        []gcActiveMember      `json:"active"`
	Chunks        []gcManifestChunk     `json:"chunks"`
	Tombstones    []gcManifestTombstone `json:"tombstones"`
	SnapshotBytes int                   `json:"snapshotBytes"`
	CreatedAt     string                `json:"createdAt"`
	Signature     string                `json:"signature"`
}

type gcAttestation struct {
	Format        string            `json:"format"`
	Generation    uint64            `json:"generation"`
	DeviceID      string            `json:"deviceId"`
	Counter       uint64            `json:"counter"`
	PrevDigest    string            `json:"prevDigest"`
	Applied       map[string]uint64 `json:"applied"`
	OwnAllocated  uint64            `json:"ownAllocated"`
	OwnPushed     uint64            `json:"ownPushed"`
	AckCheckpoint string            `json:"ackCheckpoint"`
	IssuedAt      string            `json:"issuedAt"`
	Signature     string            `json:"signature"`
}

type gcTombstoneRef struct {
	RecordHash string `json:"recordHash"`
	VVDigest   string `json:"vvDigest"`
}

type gcCommit struct {
	Format          string            `json:"format"`
	Generation      uint64            `json:"generation"`
	CheckpointID    string            `json:"checkpointId"`
	ManifestDigest  string            `json:"manifestDigest"`
	PrevDigest      string            `json:"prevDigest"`
	Floor           map[string]uint64 `json:"floor"`
	PruneTombstones []gcTombstoneRef  `json:"pruneTombstones"`
	Leader          string            `json:"leader"`
	Epoch           string            `json:"epoch"`
	CreatedAt       string            `json:"createdAt"`
	Signature       string            `json:"signature"`
}

type gcChunk struct {
	Format       string `json:"format"`
	Generation   uint64 `json:"generation"`
	CheckpointID string `json:"checkpointId"`
	Index        int    `json:"index"`
	Total        int    `json:"total"`
	Nonce        []byte `json:"nonce"`
	Ciphertext   []byte `json:"ciphertext"`
}

type gcSnapshotRecord struct {
	Collection string            `json:"collection"`
	RecordID   string            `json:"recordId"`
	Deleted    bool              `json:"deleted"`
	HLC        uint64            `json:"hlc"`
	VV         map[string]uint64 `json:"vv"`
	SeenVV     map[string]uint64 `json:"seenVv"`
	Origin     string            `json:"origin"`
	OpSeq      uint64            `json:"opSeq"`
	Data       json.RawMessage   `json:"data,omitempty"`
}

type gcSnapshot struct {
	Format  string             `json:"format"`
	Records []gcSnapshotRecord `json:"records"`
}

type gcLocalState struct {
	Format        string            `json:"format"`
	Generation    uint64            `json:"generation,omitempty"`
	Digest        string            `json:"digest,omitempty"`
	Floor         map[string]uint64 `json:"floor,omitempty"`
	Bootstrap     bool              `json:"bootstrap,omitempty"`
	AttestCounter uint64            `json:"attestCounter,omitempty"`
	AttestDigest  string            `json:"attestDigest,omitempty"`
	Tombstones    map[string]string `json:"tombstones,omitempty"`
}

func gcAttestKey(generation uint64, deviceID string) string {
	return fmt.Sprintf("%sattest-%012d-%s.json", gcPrefix, generation, deviceID)
}

func gcManifestKey(generation uint64, checkpointID string) string {
	return fmt.Sprintf("%smanifest-%012d-%s.json", gcPrefix, generation, checkpointID)
}

func gcChunkKey(generation uint64, checkpointID string, index int) string {
	return fmt.Sprintf("%schunk-%012d-%s-%04d.json", gcPrefix, generation, checkpointID, index)
}

func gcCommitKey(generation uint64) string {
	return fmt.Sprintf("%scommit-%012d.json", gcPrefix, generation)
}

func gcValidCheckpointID(value string) bool {
	return isLowerHex(value, 64)
}

func gcValidDigest(value string) bool {
	return isLowerHex(value, 64)
}

func gcPositiveGeneration(value uint64) bool {
	return value > 0 && value < uint64(1)<<62
}

func gcParseDigits(value string) (uint64, bool) {
	if value == "" || len(value) > 20 {
		return 0, false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseGCAttestKey(key string) (uint64, string, bool) {
	if !strings.HasPrefix(key, gcPrefix+"attest-") || !strings.HasSuffix(key, ".json") {
		return 0, "", false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(key, gcPrefix+"attest-"), ".json")
	if len(body) != 12+1+16 || body[12] != '-' {
		return 0, "", false
	}
	gen, ok := gcParseDigits(body[:12])
	if !ok || !gcPositiveGeneration(gen) || !isValidDeviceID(body[13:]) {
		return 0, "", false
	}
	return gen, body[13:], true
}

func parseGCManifestKey(key string) (uint64, string, bool) {
	if !strings.HasPrefix(key, gcPrefix+"manifest-") || !strings.HasSuffix(key, ".json") {
		return 0, "", false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(key, gcPrefix+"manifest-"), ".json")
	if len(body) != 12+1+64 || body[12] != '-' {
		return 0, "", false
	}
	gen, ok := gcParseDigits(body[:12])
	if !ok || !gcPositiveGeneration(gen) || !gcValidCheckpointID(body[13:]) {
		return 0, "", false
	}
	return gen, body[13:], true
}

func parseGCChunkKey(key string) (uint64, string, int, bool) {
	if !strings.HasPrefix(key, gcPrefix+"chunk-") || !strings.HasSuffix(key, ".json") {
		return 0, "", 0, false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(key, gcPrefix+"chunk-"), ".json")
	if len(body) != 12+1+64+1+4 || body[12] != '-' || body[77] != '-' {
		return 0, "", 0, false
	}
	gen, ok := gcParseDigits(body[:12])
	if !ok || !gcPositiveGeneration(gen) || !gcValidCheckpointID(body[13:77]) {
		return 0, "", 0, false
	}
	idx, ok := gcParseDigits(body[78:])
	if !ok || idx > 9999 {
		return 0, "", 0, false
	}
	return gen, body[13:77], int(idx), true
}

func parseGCCommitKey(key string) (uint64, bool) {
	if !strings.HasPrefix(key, gcPrefix+"commit-") || !strings.HasSuffix(key, ".json") {
		return 0, false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(key, gcPrefix+"commit-"), ".json")
	if len(body) != 12 {
		return 0, false
	}
	gen, ok := gcParseDigits(body)
	if !ok || !gcPositiveGeneration(gen) {
		return 0, false
	}
	return gen, true
}

func gcIsKey(key string) bool { return strings.HasPrefix(key, gcPrefix) }

func gcMessage(domain string, parts ...string) []byte {
	var b strings.Builder
	b.WriteString(domain)
	for _, part := range parts {
		b.WriteByte(0)
		b.WriteString(part)
	}
	return []byte(b.String())
}

func gcHashHex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func gcJSONString(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", ErrIntegrity
	}
	return string(raw), nil
}

func gcSign(identity deviceIdentity, message []byte) (string, error) {
	if err := validateIdentity(identity); err != nil {
		return "", ErrInvalidInput
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(identity.SigningKey), message)), nil
}

func gcVerify(signingKeyEncoded string, message []byte, signature string) error {
	pub, err := signingPublicKey(signingKeyEncoded)
	if err != nil {
		return ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrIntegrity
	}
	if !ed25519.Verify(pub, message, sig) {
		return ErrIntegrity
	}
	return nil
}

func gcVVText(vv map[string]uint64) (string, error) {
	if len(vv) == 0 || len(vv) > maxEpochs {
		return "", ErrIntegrity
	}
	raw, err := marshalVV(vv)
	if err != nil {
		return "", ErrIntegrity
	}
	if _, err := unmarshalVV(raw); err != nil {
		return "", ErrIntegrity
	}
	return raw, nil
}

func gcVVDigest(vv map[string]uint64) (string, error) {
	text, err := gcVVText(vv)
	if err != nil {
		return "", err
	}
	return gcHashHex([]byte(text)), nil
}

func gcTombstoneRefFor(collection, recordID string, vv map[string]uint64) (gcTombstoneRef, error) {
	if !validCollection(collection) || !validRecordID(recordID) {
		return gcTombstoneRef{}, ErrIntegrity
	}
	vvDigest, err := gcVVDigest(vv)
	if err != nil {
		return gcTombstoneRef{}, err
	}
	return gcTombstoneRef{RecordHash: recordHash(collection, recordID), VVDigest: vvDigest}, nil
}

func gcTombstoneKey(ref gcTombstoneRef) string {
	return ref.RecordHash + ":" + ref.VVDigest
}

func gcValidateRef(ref gcTombstoneRef) error {
	if !isLowerHex(ref.RecordHash, 64) || !isLowerHex(ref.VVDigest, 64) {
		return ErrIntegrity
	}
	return nil
}

func gcSortTombstones(items []gcManifestTombstone) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].RecordHash != items[j].RecordHash {
			return items[i].RecordHash < items[j].RecordHash
		}
		return items[i].VVDigest < items[j].VVDigest
	})
}

func gcSortRefs(items []gcTombstoneRef) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].RecordHash != items[j].RecordHash {
			return items[i].RecordHash < items[j].RecordHash
		}
		return items[i].VVDigest < items[j].VVDigest
	})
}

func gcSortKeys(v map[string]uint64) []string {
	keys := make([]string, 0, len(v))
	for key := range v {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func gcValidateSeqMap(values map[string]uint64, allowZero bool) error {
	if len(values) > 4096 {
		return ErrIntegrity
	}
	for origin, seq := range values {
		if !isValidDeviceID(origin) || seq > gcSeqLimit || (!allowZero && seq == 0) {
			return ErrIntegrity
		}
	}
	return nil
}

func gcCloneSeqMap(values map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func gcFloorAtLeast(floor, prev map[string]uint64) bool {
	for origin, seq := range prev {
		if floor[origin] < seq {
			return false
		}
	}
	return true
}

func gcSeqMapsEqual(a, b map[string]uint64) bool {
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

func gcSeqMapJSON(values map[string]uint64) (string, error) {
	if values == nil {
		values = map[string]uint64{}
	}
	return gcJSONString(values)
}

func gcParseTimestamp(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.IsZero() {
		return time.Time{}, ErrIntegrity
	}
	return parsed.UTC(), nil
}

func gcDeviceDigest(row deviceRow) string {
	rec := row.record()
	return gcHashHex(gcMessage(gcManifestFormat, rec.Format, rec.DeviceID, rec.Name, rec.SigningKey, rec.WrappingKey, rec.CreatedAt, rec.ApprovedBy))
}

func gcActiveMembers(rows map[string]deviceRow) []gcActiveMember {
	members := make([]gcActiveMember, 0, len(rows))
	for id, row := range rows {
		if row.Revoked {
			continue
		}
		members = append(members, gcActiveMember{DeviceID: id, DeviceDigest: gcDeviceDigest(row)})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].DeviceID < members[j].DeviceID })
	return members
}

func gcActiveEqual(a, b []gcActiveMember) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func gcValidateActive(members []gcActiveMember) error {
	if len(members) == 0 || len(members) > 4096 {
		return ErrIntegrity
	}
	for i, member := range members {
		if !isValidDeviceID(member.DeviceID) || !gcValidDigest(member.DeviceDigest) {
			return ErrIntegrity
		}
		if i > 0 && members[i-1].DeviceID >= member.DeviceID {
			return ErrIntegrity
		}
	}
	return nil
}

func gcActiveDigest(members []gcActiveMember) (string, error) {
	if err := gcValidateActive(members); err != nil {
		return "", err
	}
	raw, err := json.Marshal(members)
	if err != nil {
		return "", ErrIntegrity
	}
	return gcHashHex(gcMessage(gcManifestSignDomain, "active", string(raw))), nil
}

func gcLeader(rows map[string]deviceRow) string {
	leader := ""
	for id, row := range rows {
		if row.Revoked {
			continue
		}
		if leader == "" || id < leader {
			leader = id
		}
	}
	return leader
}

func gcSnapshotKey(epochKey []byte, epochID string) ([]byte, error) {
	if len(epochKey) != 32 || !validEpochID(epochID) {
		return nil, ErrIntegrity
	}
	key, err := hkdf.Key(sha256.New, epochKey, nil, gcSnapshotKeyInfo+"/"+epochID, 32)
	if err != nil || len(key) != 32 {
		return nil, ErrIntegrity
	}
	return key, nil
}

func gcChunkAAD(generation uint64, checkpointID string, index, total int) []byte {
	return gcMessage(gcChunkAADDomain, strconv.FormatUint(generation, 10), checkpointID, strconv.Itoa(index), strconv.Itoa(total))
}

func gcSealChunk(key []byte, generation uint64, checkpointID string, index, total int, plaintext []byte) (gcChunk, error) {
	nonce, ciphertext, err := sealAEAD(key, gcChunkAAD(generation, checkpointID, index, total), plaintext)
	if err != nil {
		return gcChunk{}, ErrIntegrity
	}
	return gcChunk{Format: gcChunkFormat, Generation: generation, CheckpointID: checkpointID, Index: index, Total: total, Nonce: nonce, Ciphertext: ciphertext}, nil
}

func gcOpenChunk(key []byte, chunk gcChunk) ([]byte, error) {
	if chunk.Format != gcChunkFormat || chunk.Generation == 0 || !gcValidCheckpointID(chunk.CheckpointID) ||
		chunk.Index < 0 || chunk.Total <= 0 || chunk.Total > gcMaxChunks || chunk.Index >= chunk.Total ||
		len(chunk.Nonce) != 12 || len(chunk.Ciphertext) < 16 || len(chunk.Ciphertext) > gcMaxGCChunkRawBytes {
		return nil, ErrIntegrity
	}
	plain, err := openAEAD(key, gcChunkAAD(chunk.Generation, chunk.CheckpointID, chunk.Index, chunk.Total), chunk.Nonce, chunk.Ciphertext)
	if err != nil {
		return nil, ErrIntegrity
	}
	return plain, nil
}

func gcSnapshotChunks(snapshot gcSnapshot, childKey []byte, generation uint64, checkpointID string) ([]gcManifestChunk, []gcChunk, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil || len(raw) > gcMaxSnapshotBytes {
		return nil, nil, ErrIntegrity
	}

	chunks := make([][]byte, 0, (len(raw)+gcChunkPlainBytes-1)/gcChunkPlainBytes+1)
	for offset := 0; offset < len(raw); offset += gcChunkPlainBytes {
		end := offset + gcChunkPlainBytes
		if end > len(raw) {
			end = len(raw)
		}
		chunks = append(chunks, raw[offset:end])
	}
	if len(chunks) == 0 {
		chunks = append(chunks, []byte{})
	}
	if len(chunks) > gcMaxChunks {
		return nil, nil, ErrIntegrity
	}
	total := len(chunks)
	descs := make([]gcManifestChunk, 0, total)
	encoded := make([]gcChunk, 0, total)
	for index, plain := range chunks {
		chunk, err := gcSealChunk(childKey, generation, checkpointID, index, total, plain)
		if err != nil {
			return nil, nil, err
		}
		rawChunk, err := json.Marshal(chunk)
		if err != nil || len(rawChunk) > gcMaxGCChunkRawBytes {
			return nil, nil, ErrIntegrity
		}
		descs = append(descs, gcManifestChunk{Index: index, SHA256: gcHashHex(rawChunk), Bytes: len(rawChunk)})
		encoded = append(encoded, chunk)
	}
	return descs, encoded, nil
}

func gcDeriveCheckpointID(prevDigest, leader, epoch string, cut map[string]uint64, active []gcActiveMember, tombstones []gcManifestTombstone, snapshotRaw []byte) (string, error) {
	cutJSON, err := gcSeqMapJSON(cut)
	if err != nil {
		return "", err
	}
	activeJSON, err := json.Marshal(active)
	if err != nil {
		return "", ErrIntegrity
	}
	tombJSON, err := json.Marshal(tombstones)
	if err != nil {
		return "", ErrIntegrity
	}
	return gcHashHex(gcMessage(gcManifestSignDomain, "checkpoint/v1", prevDigest, leader, epoch, cutJSON, string(activeJSON), string(tombJSON), gcHashHex(snapshotRaw))), nil
}

func gcManifestSigningMessage(m gcManifest) ([]byte, error) {
	cut, err := gcSeqMapJSON(m.Cut)
	if err != nil {
		return nil, err
	}
	active, err := json.Marshal(m.Active)
	if err != nil {
		return nil, ErrIntegrity
	}
	chunks, err := json.Marshal(m.Chunks)
	if err != nil {
		return nil, ErrIntegrity
	}
	tombstones, err := json.Marshal(m.Tombstones)
	if err != nil {
		return nil, ErrIntegrity
	}
	return gcMessage(gcManifestSignDomain, gcManifestFormat,
		strconv.FormatUint(m.Generation, 10), m.CheckpointID, m.PrevDigest, m.Leader, m.Epoch,
		cut, string(active), string(chunks), string(tombstones),
		strconv.Itoa(m.SnapshotBytes), m.CreatedAt), nil
}

func gcSealManifest(identity deviceIdentity, m gcManifest) (gcManifest, []byte, error) {
	if m.Leader != identity.DeviceID {
		return gcManifest{}, nil, ErrIntegrity
	}
	m.Format = gcManifestFormat
	m.Signature = ""
	if !gcValidCheckpointID(m.CheckpointID) {
		return gcManifest{}, nil, ErrIntegrity
	}
	msg, err := gcManifestSigningMessage(m)
	if err != nil {
		return gcManifest{}, nil, err
	}
	sig, err := gcSign(identity, msg)
	if err != nil {
		return gcManifest{}, nil, err
	}
	m.Signature = sig
	raw, err := json.Marshal(m)
	if err != nil || len(raw) > gcMaxManifestBytes {
		return gcManifest{}, nil, ErrIntegrity
	}
	return m, raw, nil
}

func gcDecodeManifest(raw []byte, rows map[string]deviceRow) (gcManifest, error) {
	if len(raw) == 0 || len(raw) > gcMaxManifestBytes {
		return gcManifest{}, ErrIntegrity
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var m gcManifest
	if err := dec.Decode(&m); err != nil {
		return gcManifest{}, ErrIntegrity
	}
	if dec.More() {
		return gcManifest{}, ErrIntegrity
	}
	if m.Format != gcManifestFormat || !gcPositiveGeneration(m.Generation) || !gcValidCheckpointID(m.CheckpointID) ||
		(m.PrevDigest != "" && !gcValidDigest(m.PrevDigest)) || !isValidDeviceID(m.Leader) || !validEpochID(m.Epoch) {
		return gcManifest{}, ErrIntegrity
	}
	if err := gcValidateSeqMap(m.Cut, true); err != nil {
		return gcManifest{}, ErrIntegrity
	}
	if err := gcValidateActive(m.Active); err != nil {
		return gcManifest{}, err
	}
	if len(m.Chunks) == 0 || len(m.Chunks) > gcMaxChunks || m.SnapshotBytes < 0 || m.SnapshotBytes > gcMaxSnapshotBytes {
		return gcManifest{}, ErrIntegrity
	}
	for i, chunk := range m.Chunks {
		if chunk.Index != i || !gcValidDigest(chunk.SHA256) || chunk.Bytes <= 0 || chunk.Bytes > gcMaxGCChunkRawBytes {
			return gcManifest{}, ErrIntegrity
		}
	}
	if m.Tombstones == nil {
		m.Tombstones = []gcManifestTombstone{}
	}
	if len(m.Tombstones) > 1_000_000 {
		return gcManifest{}, ErrIntegrity
	}
	for i, tomb := range m.Tombstones {
		if !isLowerHex(tomb.RecordHash, 64) || !isLowerHex(tomb.VVDigest, 64) {
			return gcManifest{}, ErrIntegrity
		}
		if _, err := gcParseTimestamp(tomb.FirstSeenAt); err != nil {
			return gcManifest{}, ErrIntegrity
		}
		if i > 0 {
			prev := m.Tombstones[i-1]
			if prev.RecordHash > tomb.RecordHash || (prev.RecordHash == tomb.RecordHash && prev.VVDigest >= tomb.VVDigest) {
				return gcManifest{}, ErrIntegrity
			}
		}
	}
	if _, err := gcParseTimestamp(m.CreatedAt); err != nil {
		return gcManifest{}, ErrIntegrity
	}
	if m.Leader != m.Active[0].DeviceID {
		return gcManifest{}, ErrIntegrity
	}

	if _, ok := rows[m.Leader]; !ok {
		return gcManifest{}, ErrIntegrity
	}
	msg, err := gcManifestSigningMessage(m)
	if err != nil {
		return gcManifest{}, err
	}
	if err := gcVerify(rows[m.Leader].SigningKey, msg, m.Signature); err != nil {
		return gcManifest{}, err
	}
	return m, nil
}

func gcAttestSigningMessage(a gcAttestation) ([]byte, error) {
	applied, err := gcSeqMapJSON(a.Applied)
	if err != nil {
		return nil, err
	}
	return gcMessage(gcAttestSignDomain, gcAttestFormat,
		strconv.FormatUint(a.Generation, 10), a.DeviceID, strconv.FormatUint(a.Counter, 10),
		a.PrevDigest, applied, strconv.FormatUint(a.OwnAllocated, 10), strconv.FormatUint(a.OwnPushed, 10),
		a.AckCheckpoint, a.IssuedAt), nil
}

func gcSealAttestation(identity deviceIdentity, a gcAttestation) (gcAttestation, []byte, error) {
	if a.DeviceID != identity.DeviceID {
		return gcAttestation{}, nil, ErrIntegrity
	}
	a.Format = gcAttestFormat
	a.Signature = ""
	msg, err := gcAttestSigningMessage(a)
	if err != nil {
		return gcAttestation{}, nil, err
	}
	sig, err := gcSign(identity, msg)
	if err != nil {
		return gcAttestation{}, nil, err
	}
	a.Signature = sig
	raw, err := json.Marshal(a)
	if err != nil || len(raw) > gcMaxAttestBytes {
		return gcAttestation{}, nil, ErrIntegrity
	}
	return a, raw, nil
}

func gcDecodeAttestation(raw []byte, rows map[string]deviceRow) (gcAttestation, error) {
	if len(raw) == 0 || len(raw) > gcMaxAttestBytes {
		return gcAttestation{}, ErrIntegrity
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var a gcAttestation
	if err := dec.Decode(&a); err != nil || dec.More() {
		return gcAttestation{}, ErrIntegrity
	}
	if a.Format != gcAttestFormat || !gcPositiveGeneration(a.Generation) || !isValidDeviceID(a.DeviceID) || a.Counter == 0 ||
		(a.PrevDigest != "" && !gcValidDigest(a.PrevDigest)) || !gcValidCheckpointID(a.AckCheckpoint) ||
		a.OwnPushed > gcSeqLimit || a.OwnAllocated > gcSeqLimit || a.OwnPushed > a.OwnAllocated {
		return gcAttestation{}, ErrIntegrity
	}
	if err := gcValidateSeqMap(a.Applied, true); err != nil {
		return gcAttestation{}, ErrIntegrity
	}
	if a.Applied[a.DeviceID] != a.OwnAllocated {
		return gcAttestation{}, ErrIntegrity
	}
	if _, err := gcParseTimestamp(a.IssuedAt); err != nil {
		return gcAttestation{}, ErrIntegrity
	}
	row, ok := rows[a.DeviceID]
	if !ok {
		return gcAttestation{}, ErrIntegrity
	}
	msg, err := gcAttestSigningMessage(a)
	if err != nil {
		return gcAttestation{}, err
	}
	if err := gcVerify(row.SigningKey, msg, a.Signature); err != nil {
		return gcAttestation{}, err
	}
	return a, nil
}

func gcCommitSigningMessage(c gcCommit) ([]byte, error) {
	floor, err := gcSeqMapJSON(c.Floor)
	if err != nil {
		return nil, err
	}
	prune := c.PruneTombstones
	if prune == nil {
		prune = []gcTombstoneRef{}
	}
	pruneJSON, err := json.Marshal(prune)
	if err != nil {
		return nil, ErrIntegrity
	}
	return gcMessage(gcCommitSignDomain, gcCommitFormat,
		strconv.FormatUint(c.Generation, 10), c.CheckpointID, c.ManifestDigest, c.PrevDigest,
		floor, string(pruneJSON), c.Leader, c.Epoch, c.CreatedAt), nil
}

func gcSealCommit(identity deviceIdentity, c gcCommit) (gcCommit, []byte, error) {
	if c.Leader != identity.DeviceID {
		return gcCommit{}, nil, ErrIntegrity
	}
	c.Format = gcCommitFormat
	c.Signature = ""
	if c.PruneTombstones == nil {
		c.PruneTombstones = []gcTombstoneRef{}
	}
	gcSortRefs(c.PruneTombstones)
	msg, err := gcCommitSigningMessage(c)
	if err != nil {
		return gcCommit{}, nil, err
	}
	sig, err := gcSign(identity, msg)
	if err != nil {
		return gcCommit{}, nil, err
	}
	c.Signature = sig
	raw, err := json.Marshal(c)
	if err != nil || len(raw) > gcMaxCommitBytes {
		return gcCommit{}, nil, ErrIntegrity
	}
	return c, raw, nil
}

func gcDecodeCommit(raw []byte, rows map[string]deviceRow) (gcCommit, error) {
	if len(raw) == 0 || len(raw) > gcMaxCommitBytes {
		return gcCommit{}, ErrIntegrity
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c gcCommit
	if err := dec.Decode(&c); err != nil || dec.More() {
		return gcCommit{}, ErrIntegrity
	}
	if c.Format != gcCommitFormat || !gcPositiveGeneration(c.Generation) || !gcValidCheckpointID(c.CheckpointID) ||
		!gcValidDigest(c.ManifestDigest) || (c.PrevDigest != "" && !gcValidDigest(c.PrevDigest)) ||
		!isValidDeviceID(c.Leader) || !validEpochID(c.Epoch) {
		return gcCommit{}, ErrIntegrity
	}
	if err := gcValidateSeqMap(c.Floor, true); err != nil {
		return gcCommit{}, ErrIntegrity
	}
	if c.PruneTombstones == nil {
		c.PruneTombstones = []gcTombstoneRef{}
	}
	if len(c.PruneTombstones) > 1_000_000 {
		return gcCommit{}, ErrIntegrity
	}
	for i, ref := range c.PruneTombstones {
		if err := gcValidateRef(ref); err != nil {
			return gcCommit{}, err
		}
		if i > 0 {
			prev := c.PruneTombstones[i-1]
			if prev.RecordHash > ref.RecordHash || (prev.RecordHash == ref.RecordHash && prev.VVDigest >= ref.VVDigest) {
				return gcCommit{}, ErrIntegrity
			}
		}
	}
	if _, err := gcParseTimestamp(c.CreatedAt); err != nil {
		return gcCommit{}, ErrIntegrity
	}
	if _, ok := rows[c.Leader]; !ok {
		return gcCommit{}, ErrIntegrity
	}
	row := rows[c.Leader]
	msg, err := gcCommitSigningMessage(c)
	if err != nil {
		return gcCommit{}, err
	}
	if err := gcVerify(row.SigningKey, msg, c.Signature); err != nil {
		return gcCommit{}, err
	}
	return c, nil
}

func gcEmptyLocalState() gcLocalState {
	return gcLocalState{Format: gcPersistedStateFormat, Floor: map[string]uint64{}, Tombstones: map[string]string{}}
}

func gcLoadLocalState(ctx context.Context, q dbtx) (gcLocalState, error) {
	state := gcEmptyLocalState()
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, gcStateMetaKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return gcLocalState{}, fmt.Errorf("read sync gc state: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return gcLocalState{}, ErrIntegrity
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&state); err != nil || dec.More() {
		return gcLocalState{}, ErrIntegrity
	}
	if state.Format != gcPersistedStateFormat {
		return gcLocalState{}, ErrIntegrity
	}
	if state.Floor == nil {
		state.Floor = map[string]uint64{}
	}
	if state.Tombstones == nil {
		state.Tombstones = map[string]string{}
	}
	if err := gcValidateSeqMap(state.Floor, true); err != nil {
		return gcLocalState{}, ErrIntegrity
	}
	if (state.Generation == 0 && (state.Digest != "" || len(state.Floor) > 0)) ||
		(state.Generation > 0 && !gcValidDigest(state.Digest)) {
		return gcLocalState{}, ErrIntegrity
	}
	if state.AttestCounter == 0 && state.AttestDigest != "" || state.AttestCounter > 0 && !gcValidDigest(state.AttestDigest) {
		return gcLocalState{}, ErrIntegrity
	}
	for key, value := range state.Tombstones {
		parts := strings.Split(key, ":")
		if len(parts) != 2 || !isLowerHex(parts[0], 64) || !isLowerHex(parts[1], 64) {
			return gcLocalState{}, ErrIntegrity
		}
		if _, err := gcParseTimestamp(value); err != nil {
			return gcLocalState{}, err
		}
	}
	return state, nil
}

func gcPersistLocalState(ctx context.Context, tx *sql.Tx, state gcLocalState) error {
	if state.Format == "" {
		state.Format = gcPersistedStateFormat
	}
	if state.Floor == nil {
		state.Floor = map[string]uint64{}
	}
	if state.Tombstones == nil {
		state.Tombstones = map[string]string{}
	}
	if err := gcValidateSeqMap(state.Floor, true); err != nil {
		return ErrIntegrity
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return ErrIntegrity
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, gcStateMetaKey, string(raw))
	if err != nil {
		return fmt.Errorf("persist sync gc state: %w", err)
	}
	return nil
}

func gcSetBootstrapStateTx(ctx context.Context, tx *sql.Tx) error {
	state := gcEmptyLocalState()
	state.Bootstrap = true
	return gcPersistLocalState(ctx, tx, state)
}
