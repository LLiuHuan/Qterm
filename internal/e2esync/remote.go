package e2esync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"changeme/internal/backup"
)

const syncRemotePrefix = "qt-sync-"

type remoteObjectIndex struct {
	devices     map[string]string
	revocations map[string]string
	wraps       []string
	invites     map[string]string
	ops         map[string]map[uint64]string
}

func deviceObjectKey(deviceID string) string {
	return syncRemotePrefix + "device-" + deviceID + ".json"
}

func revocationObjectKey(deviceID string) string {
	return syncRemotePrefix + "revoke-" + deviceID + ".json"
}

func keyWrapObjectKey(epochID, recipientID string) string {
	return syncRemotePrefix + "key-" + epochID + "-" + recipientID + ".json"
}

func inviteObjectKey(pairID string) string {
	return syncRemotePrefix + "invite-" + pairID + ".json"
}

func opObjectKey(origin string, seq uint64) string {
	return fmt.Sprintf("%sop-%s-%012d.json", syncRemotePrefix, origin, seq)
}

func parseSyncRemoteKey(key string) (kind string, first string, second string, seq uint64, err error) {
	if !strings.HasPrefix(key, syncRemotePrefix) || !strings.HasSuffix(key, ".json") {
		return "", "", "", 0, ErrIntegrity
	}
	body := strings.TrimSuffix(strings.TrimPrefix(key, syncRemotePrefix), ".json")
	switch {
	case strings.HasPrefix(body, "device-"):
		id := strings.TrimPrefix(body, "device-")
		if !isValidDeviceID(id) {
			return "", "", "", 0, ErrIntegrity
		}
		return "device", id, "", 0, nil
	case strings.HasPrefix(body, "revoke-"):
		id := strings.TrimPrefix(body, "revoke-")
		if !isValidDeviceID(id) {
			return "", "", "", 0, ErrIntegrity
		}
		return "revoke", id, "", 0, nil
	case strings.HasPrefix(body, "invite-used-"):

		id := strings.TrimPrefix(body, "invite-used-")
		if !validPairID(id) {
			return "", "", "", 0, ErrIntegrity
		}
		return "inviteUsed", id, "", 0, nil
	case strings.HasPrefix(body, "invite-"):
		id := strings.TrimPrefix(body, "invite-")
		if !validPairID(id) {
			return "", "", "", 0, ErrIntegrity
		}
		return "invite", id, "", 0, nil
	case strings.HasPrefix(body, "key-"):

		rest := strings.TrimPrefix(body, "key-")
		if len(rest) != len("e-0000000000000-000000")+1+16 || rest[22] != '-' {
			return "", "", "", 0, ErrIntegrity
		}
		epochID := rest[:22]
		recipient := rest[23:]
		if !validEpochID(epochID) || !isValidDeviceID(recipient) {
			return "", "", "", 0, ErrIntegrity
		}
		return "key", epochID, recipient, 0, nil
	case strings.HasPrefix(body, "op-"):
		rest := strings.TrimPrefix(body, "op-")
		if len(rest) != 16+1+12 || rest[16] != '-' {
			return "", "", "", 0, ErrIntegrity
		}
		origin := rest[:16]
		seqText := rest[17:]
		if !isValidDeviceID(origin) {
			return "", "", "", 0, ErrIntegrity
		}
		seq, convErr := parseInt64(seqText)
		if convErr != nil || seq <= 0 {
			return "", "", "", 0, ErrIntegrity
		}
		return "op", origin, "", uint64(seq), nil
	default:
		return "", "", "", 0, ErrIntegrity
	}
}

func indexSyncObjects(rawKeys []string) (remoteObjectIndex, error) {
	index := remoteObjectIndex{
		devices:     make(map[string]string),
		revocations: make(map[string]string),
		invites:     make(map[string]string),
		ops:         make(map[string]map[uint64]string),
	}
	sorted := append([]string(nil), rawKeys...)
	sort.Strings(sorted)
	for _, key := range sorted {
		if !strings.HasPrefix(key, syncRemotePrefix) {
			continue
		}
		kind, first, second, seq, err := parseSyncRemoteKey(key)
		if err != nil {
			return remoteObjectIndex{}, err
		}
		switch kind {
		case "device":
			index.devices[first] = key
		case "revoke":
			index.revocations[first] = key
		case "invite":
			index.invites[first] = key
		case "key":
			index.wraps = append(index.wraps, key)
		case "op":
			if index.ops[first] == nil {
				index.ops[first] = make(map[uint64]string)
			}
			index.ops[first][seq] = key
		default:
			_ = second
			return remoteObjectIndex{}, ErrIntegrity
		}
	}
	return index, nil
}

func listRemoteSyncIndex(ctx context.Context, store backup.Store) (remoteObjectIndex, error) {
	infos, err := store.List(ctx, "")
	if err != nil {
		return remoteObjectIndex{}, err
	}
	keys := make([]string, 0, len(infos))
	for _, info := range infos {
		keys = append(keys, info.Key)
	}
	return indexSyncObjects(keys)
}

func putJSONObject(ctx context.Context, store backup.Store, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode sync object: %w", err)
	}
	if len(raw) > storeObjectSizeLimit() {
		return ErrInvalidInput
	}
	return store.Put(ctx, key, raw)
}

func storeObjectSizeLimit() int {

	return MaxRecordBytes + 1<<20
}

func getJSONObject(ctx context.Context, store backup.Store, key string, dst any) (bool, error) {
	raw, err := store.Get(ctx, key)
	if errors.Is(err, backup.ErrObjectNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(raw) > storeObjectSizeLimit() {
		return false, ErrIntegrity
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, ErrIntegrity
	}
	return true, nil
}

func fetchDeviceRecord(ctx context.Context, store backup.Store, index remoteObjectIndex, deviceID string) (deviceRecord, bool, error) {
	key, ok := index.devices[deviceID]
	if !ok {
		return deviceRecord{}, false, nil
	}
	var rec deviceRecord
	found, err := getJSONObject(ctx, store, key, &rec)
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

func fetchKeyWrap(ctx context.Context, store backup.Store, key string) (keyWrapRecord, error) {
	var rec keyWrapRecord
	found, err := getJSONObject(ctx, store, key, &rec)
	if err != nil {
		return keyWrapRecord{}, err
	}
	if !found {
		return keyWrapRecord{}, ErrIntegrity
	}
	return rec, nil
}

func parseOpObjectKey(key string) (string, uint64, error) {
	kind, origin, _, seq, err := parseSyncRemoteKey(key)
	if err != nil || kind != "op" {
		return "", 0, ErrIntegrity
	}
	return origin, seq, nil
}
