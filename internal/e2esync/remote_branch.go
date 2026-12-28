package e2esync

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"changeme/internal/backup"
)

const (
	branchObjectFormat          = "qterm-sync-branch/v1"
	branchObjectPrefix          = "qt-sync-branch-"
	branchMaxBytes              = 4 << 20
	branchReserveBytes          = 64 << 10
	branchBudgetBytes           = branchMaxBytes - branchReserveBytes
	branchMaxGeneration         = uint64(1)<<62 - 1
	branchObservationsMetaKey   = "branch_observations"
	branchReserveWithKeyring    = 2
	branchReserveWithoutKeyring = 5
	backupKeyringObjectKey      = "keyring.json"
	inviteUsedFormat            = "qterm-sync-invite-used/v1"
)

type inviteUsedRecord struct {
	Format          string `json:"format"`
	PairID          string `json:"pairId"`
	InviterDeviceID string `json:"inviterDeviceId"`
	DeviceID        string `json:"deviceId"`
	ConsumedAt      string `json:"consumedAt"`
	Signature       string `json:"signature"`
}

func inviteUsedObjectKey(pairID string) string {
	return syncRemotePrefix + "invite-used-" + pairID + ".json"
}

func inviteUsedMessage(pairID, inviterDeviceID, deviceID, consumedAt string) []byte {

	return []byte(inviteUsedFormat + "\x00" + pairID + "\x00" + inviterDeviceID + "\x00" + deviceID + "\x00" + consumedAt)
}

func newInviteUsedRecord(pairID, inviterDeviceID string, identity deviceIdentity, now time.Time) (inviteUsedRecord, error) {
	if !validPairID(pairID) || !isValidDeviceID(inviterDeviceID) || !isValidDeviceID(identity.DeviceID) {
		return inviteUsedRecord{}, ErrInvalidInput
	}
	if err := validateIdentity(identity); err != nil {
		return inviteUsedRecord{}, ErrInvalidInput
	}
	rec := inviteUsedRecord{
		Format:          inviteUsedFormat,
		PairID:          pairID,
		InviterDeviceID: inviterDeviceID,
		DeviceID:        identity.DeviceID,
		ConsumedAt:      now.UTC().Format(time.RFC3339Nano),
	}
	sig := ed25519.Sign(ed25519.PrivateKey(identity.SigningKey), inviteUsedMessage(rec.PairID, rec.InviterDeviceID, rec.DeviceID, rec.ConsumedAt))
	rec.Signature = base64Encode(sig)
	return rec, nil
}

func verifyInviteUsedRecord(rec inviteUsedRecord, signerSigningKey string) error {
	if rec.Format != inviteUsedFormat || !validPairID(rec.PairID) || !isValidDeviceID(rec.InviterDeviceID) || !isValidDeviceID(rec.DeviceID) {
		return ErrIntegrity
	}
	if _, err := time.Parse(time.RFC3339Nano, rec.ConsumedAt); err != nil {
		return ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(rec.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrIntegrity
	}
	pub, err := signingPublicKey(signerSigningKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return ErrIntegrity
	}
	if !ed25519.Verify(pub, inviteUsedMessage(rec.PairID, rec.InviterDeviceID, rec.DeviceID, rec.ConsumedAt), sig) {
		return ErrIntegrity
	}
	return nil
}

func decodeInviteUsedRecord(raw []byte) (inviteUsedRecord, error) {
	var rec inviteUsedRecord
	if len(raw) == 0 || len(raw) > storeObjectSizeLimit() {
		return inviteUsedRecord{}, ErrIntegrity
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		return inviteUsedRecord{}, ErrIntegrity
	}
	return rec, nil
}

func branchObjectKey(owner string) string {
	return branchObjectPrefix + owner + ".json"
}

func parseBranchFileKey(key string) (string, bool) {
	if !strings.HasPrefix(key, branchObjectPrefix) || !strings.HasSuffix(key, ".json") {
		return "", false
	}
	owner := strings.TrimSuffix(strings.TrimPrefix(key, branchObjectPrefix), ".json")
	if !isValidDeviceID(owner) || branchObjectKey(owner) != key {
		return "", false
	}
	return owner, true
}

type remoteCandidate struct {
	Key    string
	Source string
	Raw    []byte
}

type branchSnapshot struct {
	Owner      string
	Generation uint64
	Digest     string
}

func (s branchSnapshot) observation() branchObservation {
	return branchObservation{Generation: s.Generation, Digest: s.Digest}
}

type branchObservation struct {
	Generation uint64 `json:"generation"`
	Digest     string `json:"digest"`
}

type remoteListing struct {
	BranchMode    bool
	FileKeys      []string
	Index         remoteObjectIndex
	Candidates    map[string][]remoteCandidate
	Branches      map[string]branchSnapshot
	BranchObjects map[string]map[string][]byte
	BranchDevices map[string]deviceRecord
}

type publishObject struct {
	Key string
	Raw []byte
}

type publishRequest struct {
	Identity    deviceIdentity
	Objects     []publishObject
	AllowCreate bool
	PruneKeys   []string
	Now         time.Time
}

type publishResult struct {
	Changed  bool
	Created  bool
	Snapshot branchSnapshot
	Observed map[string]branchSnapshot
}

type consumeInviteRequest struct {
	Identity        deviceIdentity
	PairID          string
	InviterDeviceID string
	DeviceRecord    []byte
	UsedKey         string
	UsedRaw         []byte
	InviteKey       string
	Now             time.Time

	AllowResume bool
}

type outboxEntry struct {
	Seq uint64
	Key string
	Raw []byte
}

type syncRemote interface {
	BranchMode() bool
	List(ctx context.Context) (*remoteListing, error)
	Fetch(ctx context.Context, listing *remoteListing, key string) ([]remoteCandidate, error)
	Publish(ctx context.Context, req publishRequest) (publishResult, error)
	ConsumeInvite(ctx context.Context, req consumeInviteRequest) (publishResult, error)
	Delete(ctx context.Context, key string) error
	PutRaw(ctx context.Context, key string, raw []byte) error
	CleanupOwnBranch(ctx context.Context, owner string) error

	storeForLegacy() backup.Store
}

func newSyncRemote(store backup.Store, target backup.TargetConfig) syncRemote {
	switch target.Kind {
	case backup.TargetGitHubGist, backup.TargetGiteeSnippet:
		return &branchRemote{store: store, kind: target.Kind}
	default:
		return &objectStoreRemote{store: store}
	}
}

type objectStoreRemote struct {
	store backup.Store
}

func (r *objectStoreRemote) BranchMode() bool { return false }

func (r *objectStoreRemote) List(ctx context.Context) (*remoteListing, error) {
	infos, err := r.store.List(ctx, "")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(infos))
	for _, info := range infos {
		keys = append(keys, info.Key)
	}
	sort.Strings(keys)
	index, err := indexSyncObjects(keys)
	if err != nil {
		return nil, err
	}
	return &remoteListing{FileKeys: keys, Index: index}, nil
}

func (r *objectStoreRemote) Fetch(ctx context.Context, listing *remoteListing, key string) ([]remoteCandidate, error) {
	_ = listing
	raw, err := r.store.Get(ctx, key)
	if errors.Is(err, backup.ErrObjectNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > storeObjectSizeLimit() {
		return nil, ErrIntegrity
	}
	return []remoteCandidate{{Key: key, Raw: raw}}, nil
}

func (r *objectStoreRemote) Publish(ctx context.Context, req publishRequest) (publishResult, error) {
	for _, obj := range req.Objects {
		if len(obj.Raw) == 0 || len(obj.Raw) > storeObjectSizeLimit() || !json.Valid(obj.Raw) {
			return publishResult{}, ErrInvalidInput
		}
		if err := r.store.Put(ctx, obj.Key, obj.Raw); err != nil {
			return publishResult{}, err
		}
	}
	return publishResult{Changed: len(req.Objects) > 0, Created: len(req.Objects) > 0}, nil
}

func (r *objectStoreRemote) ConsumeInvite(ctx context.Context, req consumeInviteRequest) (publishResult, error) {
	if len(req.DeviceRecord) == 0 || len(req.DeviceRecord) > storeObjectSizeLimit() || !json.Valid(req.DeviceRecord) {
		return publishResult{}, ErrInvalidInput
	}
	if err := r.store.Put(ctx, deviceObjectKey(req.Identity.DeviceID), req.DeviceRecord); err != nil {
		return publishResult{}, err
	}
	if err := r.store.Delete(ctx, req.InviteKey); err != nil {
		return publishResult{}, err
	}
	return publishResult{Changed: true, Created: true}, nil
}

func (r *objectStoreRemote) Delete(ctx context.Context, key string) error {
	return r.store.Delete(ctx, key)
}

func (r *objectStoreRemote) PutRaw(ctx context.Context, key string, raw []byte) error {
	if len(raw) == 0 || len(raw) > storeObjectSizeLimit() || !json.Valid(raw) {
		return ErrInvalidInput
	}
	return r.store.Put(ctx, key, raw)
}

func (r *objectStoreRemote) CleanupOwnBranch(context.Context, string) error { return nil }

type branchRemote struct {
	store backup.Store
	kind  backup.TargetKind
}

func (r *branchRemote) BranchMode() bool { return true }

func (r *branchRemote) List(ctx context.Context) (*remoteListing, error) {
	return listBranchRemote(ctx, r.store)
}

func (r *branchRemote) Fetch(ctx context.Context, listing *remoteListing, key string) ([]remoteCandidate, error) {
	_ = ctx
	if listing == nil {
		return nil, ErrIntegrity
	}
	candidates := listing.Candidates[key]
	if len(candidates) == 0 {
		return nil, nil
	}
	out := make([]remoteCandidate, len(candidates))
	copy(out, candidates)
	return out, nil
}

func (r *branchRemote) Delete(ctx context.Context, key string) error {
	_ = ctx
	_ = key

	return backup.ErrTargetRejected
}

func (r *branchRemote) PutRaw(ctx context.Context, key string, raw []byte) error {
	_ = ctx
	_ = key
	_ = raw

	return backup.ErrTargetRejected
}

func (r *branchRemote) CleanupOwnBranch(ctx context.Context, owner string) error {
	if !isValidDeviceID(owner) {
		return ErrInvalidInput
	}
	err := r.store.Delete(ctx, branchObjectKey(owner))
	if errors.Is(err, backup.ErrObjectNotFound) {
		return nil
	}
	return err
}

func listBranchRemote(ctx context.Context, store backup.Store) (*remoteListing, error) {
	infos, err := store.List(ctx, "")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(infos))
	for _, info := range infos {
		keys = append(keys, info.Key)
	}
	sort.Strings(keys)
	listing := &remoteListing{
		BranchMode:    true,
		FileKeys:      keys,
		Candidates:    make(map[string][]remoteCandidate),
		Branches:      make(map[string]branchSnapshot),
		BranchObjects: make(map[string]map[string][]byte),
		BranchDevices: make(map[string]deviceRecord),
		Index: remoteObjectIndex{
			devices:     make(map[string]string),
			revocations: make(map[string]string),
			invites:     make(map[string]string),
			ops:         make(map[string]map[uint64]string),
		},
	}
	wrapSeen := make(map[string]struct{})
	for _, key := range keys {
		if !strings.HasPrefix(key, syncRemotePrefix) {
			continue
		}
		owner, ok := parseBranchFileKey(key)
		if !ok {
			return nil, ErrIntegrity
		}
		if _, dup := listing.Branches[owner]; dup {
			return nil, ErrIntegrity
		}
		raw, err := store.Get(ctx, key)
		if errors.Is(err, backup.ErrObjectNotFound) {
			return nil, ErrRollbackDetected
		}
		if err != nil {
			return nil, err
		}
		decoded, err := decodeSignedBranch(raw, owner)
		if err != nil {
			return nil, err
		}
		listing.Branches[owner] = decoded.snapshot
		listing.BranchObjects[owner] = decoded.objects
		listing.BranchDevices[owner] = decoded.device
		objectKeys := make([]string, 0, len(decoded.objects))
		for objectKey := range decoded.objects {
			objectKeys = append(objectKeys, objectKey)
		}
		sort.Strings(objectKeys)
		for _, objectKey := range objectKeys {
			objectRaw := decoded.objects[objectKey]
			listing.Candidates[objectKey] = append(listing.Candidates[objectKey], remoteCandidate{
				Key:    objectKey,
				Source: owner,
				Raw:    objectRaw,
			})
			kind, first, second, seq, err := parseSyncRemoteKey(objectKey)
			if err != nil {
				return nil, ErrIntegrity
			}
			switch kind {
			case "device":
				listing.Index.devices[owner] = objectKey
			case "op":
				if listing.Index.ops[owner] == nil {
					listing.Index.ops[owner] = make(map[uint64]string)
				}
				listing.Index.ops[owner][seq] = objectKey
			case "key":
				_ = first
				_ = second
				if _, seen := wrapSeen[objectKey]; !seen {
					wrapSeen[objectKey] = struct{}{}
					listing.Index.wraps = append(listing.Index.wraps, objectKey)
				}
			case "revoke":
				listing.Index.revocations[first] = objectKey
			case "invite":
				listing.Index.invites[first] = objectKey
			case "inviteUsed":

			default:
				return nil, ErrIntegrity
			}
		}
	}
	sort.Strings(listing.Index.wraps)
	return listing, nil
}

func encodeBranchBody(owner string, generation uint64, objects map[string]json.RawMessage) ([]byte, error) {
	if !isValidDeviceID(owner) || generation == 0 || generation > branchMaxGeneration || len(objects) == 0 {
		return nil, ErrIntegrity
	}
	keys := make([]string, 0, len(objects))
	for key := range objects {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	buf := make([]byte, 0, 256)
	buf = append(buf, `{"format":`...)
	formatJSON, err := json.Marshal(branchObjectFormat)
	if err != nil {
		return nil, ErrIntegrity
	}
	buf = append(buf, formatJSON...)
	buf = append(buf, `,"owner":`...)
	ownerJSON, err := json.Marshal(owner)
	if err != nil {
		return nil, ErrIntegrity
	}
	buf = append(buf, ownerJSON...)
	buf = append(buf, `,"generation":`...)
	buf = fmt.Appendf(buf, "%d", generation)
	buf = append(buf, `,"objects":{`...)
	for i, key := range keys {
		raw := objects[key]
		if len(raw) == 0 || !json.Valid(raw) {
			return nil, ErrIntegrity
		}
		if i > 0 {
			buf = append(buf, ',')
		}
		keyJSON, err := json.Marshal(key)
		if err != nil {
			return nil, ErrIntegrity
		}
		buf = append(buf, keyJSON...)
		buf = append(buf, ':')
		buf = append(buf, raw...)
	}
	buf = append(buf, `}}`...)
	return buf, nil
}

func branchSigningMessage(body []byte) []byte {
	msg := make([]byte, 0, len(branchObjectFormat)+1+len(body))
	msg = append(msg, branchObjectFormat...)
	msg = append(msg, 0)
	msg = append(msg, body...)
	return msg
}

func encodeSignedBranch(identity deviceIdentity, generation uint64, objects map[string][]byte) ([]byte, string, error) {
	if err := validateIdentity(identity); err != nil {
		return nil, "", ErrInvalidInput
	}
	rawObjects := make(map[string]json.RawMessage, len(objects))
	for key, raw := range objects {
		rawObjects[key] = json.RawMessage(raw)
	}
	body, err := encodeBranchBody(identity.DeviceID, generation, rawObjects)
	if err != nil {
		return nil, "", err
	}
	sig := ed25519.Sign(ed25519.PrivateKey(identity.SigningKey), branchSigningMessage(body))
	sigJSON, err := json.Marshal(base64Encode(sig))
	if err != nil {
		return nil, "", ErrIntegrity
	}

	full := make([]byte, 0, len(body)+len(`, "signature":`)+len(sigJSON))
	full = append(full, body[:len(body)-1]...)
	full = append(full, `,"signature":`...)
	full = append(full, sigJSON...)
	full = append(full, '}')
	digest := sha256.Sum256(full)
	return full, hex.EncodeToString(digest[:]), nil
}

type branchDecoded struct {
	snapshot branchSnapshot
	objects  map[string][]byte
	device   deviceRecord
}

func decodeSignedBranch(raw []byte, expectedOwner string) (*branchDecoded, error) {
	if len(raw) == 0 || len(raw) > branchMaxBytes {
		return nil, ErrIntegrity
	}
	var doc struct {
		Format     string                     `json:"format"`
		Owner      string                     `json:"owner"`
		Generation uint64                     `json:"generation"`
		Objects    map[string]json.RawMessage `json:"objects"`
		Signature  string                     `json:"signature"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, ErrIntegrity
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, ErrIntegrity
	}
	if doc.Format != branchObjectFormat || doc.Owner != expectedOwner || !isValidDeviceID(doc.Owner) {
		return nil, ErrIntegrity
	}
	if doc.Generation == 0 || doc.Generation > branchMaxGeneration || len(doc.Objects) == 0 {
		return nil, ErrIntegrity
	}
	deviceRec, err := validateBranchObjectSet(doc.Owner, doc.Objects)
	if err != nil {
		return nil, err
	}

	body, err := encodeBranchBody(doc.Owner, doc.Generation, doc.Objects)
	if err != nil {
		return nil, err
	}
	sig, err := base64.StdEncoding.DecodeString(doc.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, ErrIntegrity
	}
	pub, err := signingPublicKey(deviceRec.SigningKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, ErrIntegrity
	}
	if !ed25519.Verify(pub, branchSigningMessage(body), sig) {
		return nil, ErrIntegrity
	}
	sigJSON, err := json.Marshal(doc.Signature)
	if err != nil {
		return nil, ErrIntegrity
	}
	canonical := make([]byte, 0, len(body)+len(sigJSON)+16)
	canonical = append(canonical, body[:len(body)-1]...)
	canonical = append(canonical, `,"signature":`...)
	canonical = append(canonical, sigJSON...)
	canonical = append(canonical, '}')
	if !bytes.Equal(canonical, raw) {
		return nil, ErrIntegrity
	}
	objects := make(map[string][]byte, len(doc.Objects))
	for key, value := range doc.Objects {
		copied := make([]byte, len(value))
		copy(copied, value)
		objects[key] = copied
	}
	digest := sha256.Sum256(raw)
	return &branchDecoded{
		snapshot: branchSnapshot{Owner: doc.Owner, Generation: doc.Generation, Digest: hex.EncodeToString(digest[:])},
		objects:  objects,
		device:   deviceRec,
	}, nil
}

func validateBranchObjectSet(owner string, objects map[string]json.RawMessage) (deviceRecord, error) {
	if len(objects) == 0 {
		return deviceRecord{}, ErrIntegrity
	}
	var deviceRec deviceRecord
	deviceCount := 0
	for key, raw := range objects {
		kind, first, second, seq, err := parseSyncRemoteKey(key)
		if err != nil {
			return deviceRecord{}, ErrIntegrity
		}
		if len(raw) == 0 || !json.Valid(raw) {
			return deviceRecord{}, ErrIntegrity
		}
		switch kind {
		case "device":
			if key != deviceObjectKey(owner) || first != owner {
				return deviceRecord{}, ErrIntegrity
			}
			var rec deviceRecord
			if err := json.Unmarshal(raw, &rec); err != nil || rec.DeviceID != owner || rec.Format != deviceRecordFormat {
				return deviceRecord{}, ErrIntegrity
			}
			deviceRec = rec
			deviceCount++
		case "op":
			if first != owner {
				return deviceRecord{}, ErrIntegrity
			}
			var header struct {
				Format string `json:"format"`
				Origin string `json:"origin"`
				Seq    uint64 `json:"seq"`
			}
			if err := json.Unmarshal(raw, &header); err != nil || header.Format != opFormat || header.Origin != owner || header.Seq != seq {
				return deviceRecord{}, ErrIntegrity
			}
		case "key":
			var rec keyWrapRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				return deviceRecord{}, ErrIntegrity
			}
			if rec.Format != keyWrapFormat || rec.SenderDeviceID != owner || rec.EpochID != first || rec.RecipientDeviceID != second {
				return deviceRecord{}, ErrIntegrity
			}
		case "revoke":
			var rec revocationRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				return deviceRecord{}, ErrIntegrity
			}
			if rec.Format != revocationRecordFormat || rec.RevokedBy != owner || rec.DeviceID != first {
				return deviceRecord{}, ErrIntegrity
			}
		case "invite":
			var rec inviteObject
			if err := json.Unmarshal(raw, &rec); err != nil {
				return deviceRecord{}, ErrIntegrity
			}
			if rec.Format != inviteFormat || rec.PairID != first {
				return deviceRecord{}, ErrIntegrity
			}
		case "inviteUsed":
			var rec inviteUsedRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				return deviceRecord{}, ErrIntegrity
			}
			if rec.Format != inviteUsedFormat || rec.PairID != first || rec.DeviceID != owner {
				return deviceRecord{}, ErrIntegrity
			}
		default:
			return deviceRecord{}, ErrIntegrity
		}
	}
	if deviceCount != 1 {
		return deviceRecord{}, ErrIntegrity
	}
	return deviceRec, nil
}

func validateBranchObjectForOwner(owner, key string, raw []byte) error {
	if !isValidDeviceID(owner) || len(raw) == 0 || !json.Valid(raw) {
		return ErrIntegrity
	}
	kind, first, second, seq, err := parseSyncRemoteKey(key)
	if err != nil {
		return ErrIntegrity
	}
	switch kind {
	case "device":
		if key != deviceObjectKey(owner) || first != owner {
			return ErrIntegrity
		}
		var rec deviceRecord
		if err := json.Unmarshal(raw, &rec); err != nil || rec.DeviceID != owner || rec.Format != deviceRecordFormat {
			return ErrIntegrity
		}
	case "op":
		if first != owner {
			return ErrIntegrity
		}
		var header struct {
			Format string `json:"format"`
			Origin string `json:"origin"`
			Seq    uint64 `json:"seq"`
		}
		if err := json.Unmarshal(raw, &header); err != nil || header.Format != opFormat || header.Origin != owner || header.Seq != seq {
			return ErrIntegrity
		}
	case "key":
		var rec keyWrapRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return ErrIntegrity
		}
		if rec.Format != keyWrapFormat || rec.SenderDeviceID != owner || rec.EpochID != first || rec.RecipientDeviceID != second {
			return ErrIntegrity
		}
	case "revoke":
		var rec revocationRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return ErrIntegrity
		}
		if rec.Format != revocationRecordFormat || rec.RevokedBy != owner || rec.DeviceID != first {
			return ErrIntegrity
		}
	case "invite":
		var rec inviteObject
		if err := json.Unmarshal(raw, &rec); err != nil {
			return ErrIntegrity
		}
		if rec.Format != inviteFormat || rec.PairID != first {
			return ErrIntegrity
		}
	case "inviteUsed":
		var rec inviteUsedRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return ErrIntegrity
		}
		if rec.Format != inviteUsedFormat || rec.PairID != first || rec.DeviceID != owner {
			return ErrIntegrity
		}
	default:
		return ErrIntegrity
	}
	return nil
}

func branchCreateCapacityOK(listing *remoteListing, kind backup.TargetKind) bool {
	limit, ok := backup.SyncTargetFileLimit(kind)
	if !ok {
		return true
	}
	q := len(listing.FileKeys)
	reserve := branchReserveWithoutKeyring
	for _, key := range listing.FileKeys {
		if key == backupKeyringObjectKey {
			reserve = branchReserveWithKeyring
			break
		}
	}
	return q+1+reserve <= limit
}

func observedBranches(listing *remoteListing, override *branchSnapshot) map[string]branchSnapshot {
	out := make(map[string]branchSnapshot, len(listing.Branches)+1)
	for owner, snap := range listing.Branches {
		out[owner] = snap
	}
	if override != nil {
		out[override.Owner] = *override
	}
	return out
}

func filterObservedForRows(observed map[string]branchSnapshot, rows map[string]deviceRow) map[string]branchSnapshot {
	if len(observed) == 0 {
		return nil
	}
	out := make(map[string]branchSnapshot, len(rows))
	for owner, snap := range observed {
		if _, known := rows[owner]; known {
			out[owner] = snap
		}
	}
	return out
}

func cloneObjectMap(in map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(in))
	for key, raw := range in {
		copied := make([]byte, len(raw))
		copy(copied, raw)
		out[key] = copied
	}
	return out
}

func (r *branchRemote) Publish(ctx context.Context, req publishRequest) (publishResult, error) {
	if err := validateIdentity(req.Identity); err != nil {
		return publishResult{}, ErrInvalidInput
	}
	owner := req.Identity.DeviceID
	listing, err := r.List(ctx)
	if err != nil {
		return publishResult{}, err
	}
	merged := make(map[string][]byte)
	created := false
	var baseGeneration uint64
	if listing.BranchObjects[owner] != nil {
		rec, ok := listing.BranchDevices[owner]
		if !ok {
			return publishResult{}, ErrIntegrity
		}
		pub, _ := req.Identity.publicKeys()
		if rec.SigningKey != base64Encode(pub) || rec.DeviceID != owner {
			return publishResult{}, ErrIntegrity
		}
		merged = cloneObjectMap(listing.BranchObjects[owner])
		baseGeneration = listing.Branches[owner].Generation
	} else {
		if !req.AllowCreate {
			return publishResult{}, ErrRollbackDetected
		}
		if !branchCreateCapacityOK(listing, r.kind) {
			return publishResult{}, backup.ErrTargetCapacity
		}
		created = true
	}
	changed := created
	for _, pruneKey := range req.PruneKeys {
		kind, _, _, _, parseErr := parseSyncRemoteKey(pruneKey)
		if parseErr != nil || kind != "invite" {
			return publishResult{}, ErrIntegrity
		}
		if _, ok := merged[pruneKey]; ok {
			delete(merged, pruneKey)
			changed = true
		}
	}
	for _, obj := range req.Objects {
		if err := validateBranchObjectForOwner(owner, obj.Key, obj.Raw); err != nil {
			return publishResult{}, err
		}
		if old, ok := merged[obj.Key]; ok {
			if bytes.Equal(old, obj.Raw) {
				continue
			}
			return publishResult{}, ErrIntegrity
		}
		rawCopy := make([]byte, len(obj.Raw))
		copy(rawCopy, obj.Raw)
		merged[obj.Key] = rawCopy
		changed = true
	}
	if !changed {
		snap := listing.Branches[owner]
		return publishResult{Changed: false, Created: false, Snapshot: snap, Observed: observedBranches(listing, nil)}, nil
	}
	nextGeneration := baseGeneration + 1
	if created {
		nextGeneration = 1
	}
	if nextGeneration > branchMaxGeneration {
		return publishResult{}, backup.ErrTargetCapacity
	}
	if len(merged) == 0 {
		return publishResult{}, ErrIntegrity
	}
	raw, digest, err := encodeSignedBranch(req.Identity, nextGeneration, merged)
	if err != nil {
		return publishResult{}, err
	}
	if len(raw) > branchBudgetBytes {
		return publishResult{}, backup.ErrTargetCapacity
	}
	if err := r.store.Put(ctx, branchObjectKey(owner), raw); err != nil {
		return publishResult{}, err
	}
	snap := branchSnapshot{Owner: owner, Generation: nextGeneration, Digest: digest}
	return publishResult{
		Changed:  true,
		Created:  created,
		Snapshot: snap,
		Observed: observedBranches(listing, &snap),
	}, nil
}

func (r *branchRemote) ConsumeInvite(ctx context.Context, req consumeInviteRequest) (publishResult, error) {
	if err := validateIdentity(req.Identity); err != nil {
		return publishResult{}, ErrInvalidInput
	}
	owner := req.Identity.DeviceID
	if req.UsedKey != inviteUsedObjectKey(req.PairID) || len(req.DeviceRecord) == 0 || len(req.UsedRaw) == 0 {
		return publishResult{}, ErrInvalidInput
	}
	if err := validateBranchObjectForOwner(owner, req.UsedKey, req.UsedRaw); err != nil {
		return publishResult{}, err
	}
	usedRec, err := decodeInviteUsedRecord(req.UsedRaw)
	if err != nil || usedRec.PairID != req.PairID || usedRec.InviterDeviceID != req.InviterDeviceID || usedRec.DeviceID != owner {
		return publishResult{}, ErrIntegrity
	}

	identityPub, _ := req.Identity.publicKeys()
	identityPubText := base64Encode(identityPub)
	if err := verifyInviteUsedRecord(usedRec, identityPubText); err != nil {
		return publishResult{}, ErrIntegrity
	}
	listing, err := r.List(ctx)
	if err != nil {
		return publishResult{}, err
	}
	deviceKey := deviceObjectKey(owner)
	if existing, ok := listing.BranchObjects[owner]; ok {
		rec := listing.BranchDevices[owner]
		if rec.SigningKey != identityPubText || rec.DeviceID != owner {
			return publishResult{}, ErrIntegrity
		}
		if !bytes.Equal(existing[deviceKey], req.DeviceRecord) {
			return publishResult{}, ErrIntegrity
		}
		merged := cloneObjectMap(existing)

		if _, consumed := merged[req.UsedKey]; consumed && !req.AllowResume {
			return publishResult{}, ErrInviteUnavailable
		}
		changed := false
		if old, exists := merged[req.UsedKey]; exists {
			if !bytes.Equal(old, req.UsedRaw) {

				oldRec, decodeErr := decodeInviteUsedRecord(old)
				if decodeErr != nil || oldRec.PairID != req.PairID || oldRec.InviterDeviceID != req.InviterDeviceID || oldRec.DeviceID != owner {
					return publishResult{}, ErrIntegrity
				}
				if verifyErr := verifyInviteUsedRecord(oldRec, identityPubText); verifyErr != nil {
					return publishResult{}, ErrIntegrity
				}
			}
		} else {
			rawCopy := make([]byte, len(req.UsedRaw))
			copy(rawCopy, req.UsedRaw)
			merged[req.UsedKey] = rawCopy
			changed = true
		}
		if !changed {
			snap := listing.Branches[owner]
			return publishResult{Changed: false, Created: false, Snapshot: snap, Observed: observedBranches(listing, nil)}, nil
		}
		generation := listing.Branches[owner].Generation + 1
		if generation > branchMaxGeneration {
			return publishResult{}, backup.ErrTargetCapacity
		}
		raw, digest, err := encodeSignedBranch(req.Identity, generation, merged)
		if err != nil {
			return publishResult{}, err
		}
		if len(raw) > branchBudgetBytes {
			return publishResult{}, backup.ErrTargetCapacity
		}
		if err := r.store.Put(ctx, branchObjectKey(owner), raw); err != nil {
			return publishResult{}, err
		}
		snap := branchSnapshot{Owner: owner, Generation: generation, Digest: digest}
		return publishResult{Changed: true, Created: false, Snapshot: snap, Observed: observedBranches(listing, &snap)}, nil
	}
	if !branchCreateCapacityOK(listing, r.kind) {
		return publishResult{}, backup.ErrTargetCapacity
	}
	merged := map[string][]byte{
		deviceKey:   append([]byte(nil), req.DeviceRecord...),
		req.UsedKey: append([]byte(nil), req.UsedRaw...),
	}
	if err := validateBranchObjectForOwner(owner, deviceKey, merged[deviceKey]); err != nil {
		return publishResult{}, err
	}
	raw, digest, err := encodeSignedBranch(req.Identity, 1, merged)
	if err != nil {
		return publishResult{}, err
	}
	if len(raw) > branchBudgetBytes {
		return publishResult{}, backup.ErrTargetCapacity
	}
	if err := r.store.Put(ctx, branchObjectKey(owner), raw); err != nil {
		return publishResult{}, err
	}
	snap := branchSnapshot{Owner: owner, Generation: 1, Digest: digest}
	return publishResult{Changed: true, Created: true, Snapshot: snap, Observed: observedBranches(listing, &snap)}, nil
}

func branchPreflightOps(listing *remoteListing, identity deviceIdentity, ops []outboxEntry) error {
	if len(ops) == 0 || listing == nil || !listing.BranchMode {
		return nil
	}
	if err := validateIdentity(identity); err != nil {
		return ErrInvalidInput
	}
	owner := identity.DeviceID
	existing, ok := listing.BranchObjects[owner]
	if !ok {
		return ErrRollbackDetected
	}
	devRec := listing.BranchDevices[owner]
	pub, _ := identity.publicKeys()
	if devRec.SigningKey != base64Encode(pub) || devRec.DeviceID != owner {
		return ErrIntegrity
	}
	merged := cloneObjectMap(existing)
	for _, entry := range ops {
		if entry.Key != opObjectKey(owner, entry.Seq) {
			return ErrIntegrity
		}
		if old, exists := merged[entry.Key]; exists {
			if !bytes.Equal(old, entry.Raw) {
				return ErrIntegrity
			}
			continue
		}
		if err := validateBranchObjectForOwner(owner, entry.Key, entry.Raw); err != nil {
			return err
		}
		rawCopy := make([]byte, len(entry.Raw))
		copy(rawCopy, entry.Raw)
		merged[entry.Key] = rawCopy
	}
	generation := listing.Branches[owner].Generation + 1
	if generation > branchMaxGeneration {
		return backup.ErrTargetCapacity
	}
	raw, _, err := encodeSignedBranch(identity, generation, merged)
	if err != nil {
		return err
	}
	if len(raw) > branchBudgetBytes {
		return backup.ErrTargetCapacity
	}
	return nil
}

func (r *branchRemote) pushBatch(ctx context.Context, identity deviceIdentity, entries []outboxEntry, pruneKeys []string) ([]uint64, publishResult, error) {
	if err := validateIdentity(identity); err != nil {
		return nil, publishResult{}, ErrInvalidInput
	}
	owner := identity.DeviceID
	listing, err := r.List(ctx)
	if err != nil {
		return nil, publishResult{}, err
	}
	existing, ok := listing.BranchObjects[owner]
	if !ok {
		return nil, publishResult{}, ErrRollbackDetected
	}
	devRec := listing.BranchDevices[owner]
	pub, _ := identity.publicKeys()
	if devRec.SigningKey != base64Encode(pub) || devRec.DeviceID != owner {
		return nil, publishResult{}, ErrIntegrity
	}
	merged := cloneObjectMap(existing)
	changed := false
	for _, pruneKey := range pruneKeys {
		kind, _, _, _, parseErr := parseSyncRemoteKey(pruneKey)
		if parseErr != nil || kind != "invite" {
			return nil, publishResult{}, ErrIntegrity
		}
		if _, present := merged[pruneKey]; present {
			delete(merged, pruneKey)
			changed = true
		}
	}

	ackedExisting := make([]uint64, 0, len(entries))
	ackedAll := make([]uint64, 0, len(entries))
	added := 0
	for _, entry := range entries {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return ackedExisting, publishResult{}, err
			}
		}
		if entry.Key != opObjectKey(owner, entry.Seq) {
			return ackedExisting, publishResult{}, ErrIntegrity
		}
		if old, exists := merged[entry.Key]; exists {
			if !bytes.Equal(old, entry.Raw) {
				return ackedExisting, publishResult{}, ErrIntegrity
			}
			ackedExisting = append(ackedExisting, entry.Seq)
			ackedAll = append(ackedAll, entry.Seq)
			continue
		}
		if err := validateBranchObjectForOwner(owner, entry.Key, entry.Raw); err != nil {
			return ackedExisting, publishResult{}, err
		}
		trial := cloneObjectMap(merged)
		rawCopy := make([]byte, len(entry.Raw))
		copy(rawCopy, entry.Raw)
		trial[entry.Key] = rawCopy
		generation := listing.Branches[owner].Generation + 1
		if generation > branchMaxGeneration {
			return ackedExisting, publishResult{}, backup.ErrTargetCapacity
		}
		raw, _, encErr := encodeSignedBranch(identity, generation, trial)
		if encErr != nil {
			return ackedExisting, publishResult{}, encErr
		}
		if len(raw) > branchBudgetBytes {
			if added == 0 {

				return ackedExisting, publishResult{}, backup.ErrTargetCapacity
			}
			break
		}
		merged = trial
		changed = true
		added++
		ackedAll = append(ackedAll, entry.Seq)
	}
	if !changed {
		snap := listing.Branches[owner]
		return ackedExisting, publishResult{Changed: false, Snapshot: snap, Observed: observedBranches(listing, nil)}, nil
	}
	generation := listing.Branches[owner].Generation + 1
	if generation > branchMaxGeneration {
		return ackedExisting, publishResult{}, backup.ErrTargetCapacity
	}
	raw, digest, err := encodeSignedBranch(identity, generation, merged)
	if err != nil {
		return ackedExisting, publishResult{}, err
	}
	if len(raw) > branchBudgetBytes {

		return ackedExisting, publishResult{}, backup.ErrTargetCapacity
	}
	if err := r.store.Put(ctx, branchObjectKey(owner), raw); err != nil {
		return ackedExisting, publishResult{}, err
	}
	snap := branchSnapshot{Owner: owner, Generation: generation, Digest: digest}
	return ackedAll, publishResult{Changed: true, Snapshot: snap, Observed: observedBranches(listing, &snap)}, nil
}

func readRemoteJSON(ctx context.Context, remote syncRemote, listing *remoteListing, key string, dst any) (bool, error) {
	candidates, err := remote.Fetch(ctx, listing, key)
	if err != nil {
		return false, err
	}
	if len(candidates) == 0 {
		return false, nil
	}
	raw := candidates[0].Raw
	for _, candidate := range candidates[1:] {
		if !bytes.Equal(candidate.Raw, raw) {
			return false, ErrIntegrity
		}
	}
	if len(raw) > storeObjectSizeLimit() {
		return false, ErrIntegrity
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, ErrIntegrity
	}
	return true, nil
}

func remoteDeviceRecord(ctx context.Context, remote syncRemote, listing *remoteListing, deviceID string) (deviceRecord, bool, error) {
	if listing.BranchMode {
		rec, ok := listing.BranchDevices[deviceID]
		if !ok {
			return deviceRecord{}, false, nil
		}
		if rec.DeviceID != deviceID || rec.Format != deviceRecordFormat {
			return deviceRecord{}, false, ErrIntegrity
		}
		return rec, true, nil
	}
	key, ok := listing.Index.devices[deviceID]
	if !ok {
		return deviceRecord{}, false, nil
	}
	var rec deviceRecord
	found, err := readRemoteJSON(ctx, remote, listing, key, &rec)
	if err != nil {
		return deviceRecord{}, false, err
	}
	if !found {
		return deviceRecord{}, false, nil
	}
	if rec.DeviceID != deviceID || rec.Format != deviceRecordFormat {
		return deviceRecord{}, false, ErrIntegrity
	}
	return rec, true, nil
}

func loadBranchObservations(ctx context.Context, q dbtx) (map[string]branchObservation, error) {
	obs := make(map[string]branchObservation)
	var value string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, branchObservationsMetaKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return obs, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sync meta: %w", err)
	}
	if err := json.Unmarshal([]byte(value), &obs); err != nil {
		return nil, ErrIntegrity
	}
	if obs == nil {
		obs = make(map[string]branchObservation)
	}
	for owner, entry := range obs {
		if !isValidDeviceID(owner) || entry.Generation == 0 || entry.Generation > branchMaxGeneration || len(entry.Digest) != 64 || !isLowerHex(entry.Digest, 64) {
			return nil, ErrIntegrity
		}
	}
	return obs, nil
}

func saveBranchObservationsTx(ctx context.Context, tx *sql.Tx, obs map[string]branchObservation) error {
	raw, err := json.Marshal(obs)
	if err != nil {
		return ErrIntegrity
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, branchObservationsMetaKey, string(raw)); err != nil {
		return fmt.Errorf("write sync meta: %w", err)
	}
	return nil
}

func saveSelfObservationTx(ctx context.Context, ss *stateStore, snap branchSnapshot) error {
	if snap.Owner == "" || snap.Generation == 0 || len(snap.Digest) != 64 {
		return ErrIntegrity
	}
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("start sync state transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	obs, err := loadBranchObservations(ctx, tx)
	if err != nil {
		return err
	}
	current, exists := obs[snap.Owner]
	if exists {
		if snap.Generation < current.Generation {
			return ErrRollbackDetected
		}
		if snap.Generation == current.Generation && snap.Digest != current.Digest {
			return ErrIntegrity
		}
	}
	obs[snap.Owner] = snap.observation()
	if err := saveBranchObservationsTx(ctx, tx, obs); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sync state transaction: %w", err)
	}
	return nil
}

func mergeObservedTx(ctx context.Context, tx *sql.Tx, observed map[string]branchSnapshot) error {
	if len(observed) == 0 {
		return nil
	}
	obs, err := loadBranchObservations(ctx, tx)
	if err != nil {
		return err
	}
	changed := false
	for owner, snap := range observed {
		if !isValidDeviceID(owner) || snap.Generation == 0 || len(snap.Digest) != 64 {
			return ErrIntegrity
		}
		current, exists := obs[owner]
		if exists {
			if snap.Generation < current.Generation {
				return ErrRollbackDetected
			}
			if snap.Generation == current.Generation && snap.Digest != current.Digest {
				return ErrIntegrity
			}
			if snap.Generation == current.Generation {
				continue
			}
		}
		obs[owner] = snap.observation()
		changed = true
	}
	if !changed {
		return nil
	}
	return saveBranchObservationsTx(ctx, tx, obs)
}

func saveObservedBranches(ctx context.Context, ss *stateStore, observed map[string]branchSnapshot) error {
	if len(observed) == 0 {
		return nil
	}
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("start sync state transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mergeObservedTx(ctx, tx, observed); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sync state transaction: %w", err)
	}
	return nil
}

func pruneableInviteKeys(ctx context.Context, listing *remoteListing, rows map[string]deviceRow, owner string, now time.Time) []string {
	if listing == nil || !listing.BranchMode || !isValidDeviceID(owner) {
		return nil
	}
	ownObjects := listing.BranchObjects[owner]
	if len(ownObjects) == 0 {
		return nil
	}
	inviteKeys := make([]string, 0, len(ownObjects))
	for key := range ownObjects {
		kind, first, _, _, err := parseSyncRemoteKey(key)
		if err != nil || kind != "invite" || !validPairID(first) {
			continue
		}
		inviteKeys = append(inviteKeys, key)
	}
	if len(inviteKeys) == 0 {
		return nil
	}
	sort.Strings(inviteKeys)
	usedPairs := make(map[string]bool)
	usedKeys := make([]string, 0)
	for key := range listing.Candidates {
		kind, _, _, _, err := parseSyncRemoteKey(key)
		if err != nil || kind != "inviteUsed" {
			continue
		}
		usedKeys = append(usedKeys, key)
	}
	sort.Strings(usedKeys)
	for _, key := range usedKeys {
		kind, first, _, _, err := parseSyncRemoteKey(key)
		if err != nil || kind != "inviteUsed" || !validPairID(first) {
			continue
		}
		for _, candidate := range listing.Candidates[key] {
			if candidate.Key != key {
				continue
			}
			rec, decodeErr := decodeInviteUsedRecord(candidate.Raw)

			if decodeErr != nil || rec.Format != inviteUsedFormat || rec.PairID != first || rec.InviterDeviceID != owner {
				continue
			}

			if candidate.Source == "" || candidate.Source != rec.DeviceID {
				continue
			}
			row, known := rows[rec.DeviceID]
			if !known || row.Revoked || row.DeviceID != rec.DeviceID || row.SigningKey == "" {
				continue
			}
			if verifyInviteUsedRecord(rec, row.SigningKey) != nil {
				continue
			}
			usedPairs[first] = true
		}
	}
	out := make([]string, 0, len(inviteKeys))
	for _, key := range inviteKeys {
		kind, first, _, _, err := parseSyncRemoteKey(key)
		if err != nil || kind != "invite" {
			continue
		}
		if usedPairs[first] {
			out = append(out, key)
			continue
		}

		raw := ownObjects[key]
		if len(raw) == 0 || len(raw) > storeObjectSizeLimit() {
			continue
		}
		var rec inviteObject
		if json.Unmarshal(raw, &rec) != nil || rec.Format != inviteFormat || rec.PairID != first {
			continue
		}
		expiresAt, parseErr := time.Parse(time.RFC3339Nano, rec.ExpiresAt)
		if parseErr != nil {
			continue
		}
		if !now.Before(expiresAt) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}
