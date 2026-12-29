package e2esync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"changeme/internal/backup"
)

func (m *Manager) refreshTrustAndKeys(ctx context.Context, ss *stateStore, remote syncRemote, identity deviceIdentity, localKey []byte, keyring map[string][]byte) (bool, error) {
	listing, err := remote.List(ctx)
	if err != nil {
		return false, err
	}
	rows, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return false, err
	}
	selfRow, ok := rows[identity.DeviceID]
	if !ok {
		return false, ErrIntegrity
	}

	if err := assertRowIsKnownDevice(selfRow); err != nil {
		return false, err
	}
	selfSigning, selfWrapping := identity.publicKeys()
	if selfRow.SigningKey != base64Encode(selfSigning) || selfRow.WrappingKey != base64Encode(selfWrapping) {
		return false, ErrIntegrity
	}

	remoteRecords := make(map[string]deviceRecord)
	var obs map[string]branchObservation
	obsDirty := false
	if listing.BranchMode {
		obs, err = loadBranchObservations(ctx, ss.db)
		if err != nil {
			return false, err
		}
		for owner, rec := range listing.BranchDevices {
			if _, hasBranch := listing.Branches[owner]; !hasBranch {
				return false, ErrIntegrity
			}
			if rec.DeviceID != owner || rec.Format != deviceRecordFormat {
				return false, ErrIntegrity
			}
			remoteRecords[owner] = rec
		}
		for id := range rows {
			snap, exists := listing.Branches[id]
			if !exists {
				return false, ErrRollbackDetected
			}
			if previous, hasObs := obs[id]; hasObs {
				if snap.Generation < previous.Generation {
					return false, ErrRollbackDetected
				}
				if snap.Generation == previous.Generation && snap.Digest != previous.Digest {
					return false, ErrIntegrity
				}
				if snap.Generation > previous.Generation {
					obs[id] = snap.observation()
					obsDirty = true
				}
			} else {

				obs[id] = snap.observation()
				obsDirty = true
			}
		}
	} else {
		index := &listing.Index
		remoteIDs := make([]string, 0, len(index.devices))
		for id := range index.devices {
			remoteIDs = append(remoteIDs, id)
		}
		sort.Strings(remoteIDs)
		for _, id := range remoteIDs {
			rec, found, err := remoteDeviceRecord(ctx, remote, listing, id)
			if err != nil {
				return false, err
			}
			if !found {
				if _, known := rows[id]; known {
					return false, ErrRollbackDetected
				}
				continue
			}
			remoteRecords[id] = rec
		}
		for id := range rows {
			if _, exists := remoteRecords[id]; !exists {
				return false, ErrRollbackDetected
			}
		}
	}
	remoteIDs := make([]string, 0, len(remoteRecords))
	for id := range remoteRecords {
		remoteIDs = append(remoteIDs, id)
	}
	sort.Strings(remoteIDs)

	updates := make(map[string]deviceRow)

	for id, row := range rows {
		rec := remoteRecords[id]
		if rec.DeviceID != id || rec.Name != row.Name || rec.SigningKey != row.SigningKey ||
			rec.WrappingKey != row.WrappingKey || rec.ApprovedBy != row.ApprovedBy || rec.CreatedAt != row.CreatedAt {
			return false, ErrIntegrity
		}
		approverKey := row.SigningKey
		if rec.ApprovedBy == identity.DeviceID {
			approverKey = base64Encode(selfSigning)
		} else if approver, exists := rows[rec.ApprovedBy]; exists {
			approverKey = approver.SigningKey
		} else {
			return false, ErrIntegrity
		}
		if err := verifyDeviceRecord(rec, approverKey); err != nil {
			return false, err
		}

		if row.DisplayName != "" && row.DisplayName != rec.DisplayName {
			return false, ErrIntegrity
		}
		if row.DisplayName == "" && rec.DisplayName != "" {
			row.DisplayName = rec.DisplayName
			rows[id] = row
			updates[id] = row
		}
	}

	inserts := make([]deviceRow, 0)
	for {
		progressed := false
		for _, id := range remoteIDs {
			if _, known := rows[id]; known {
				continue
			}
			rec := remoteRecords[id]
			approver, knownApprover := rows[rec.ApprovedBy]
			if !knownApprover || approver.Revoked {
				continue
			}
			if err := validateDeviceRecordShape(rec); err != nil {
				return false, err
			}
			if err := verifyDeviceRecord(rec, approver.SigningKey); err != nil {
				return false, err
			}
			if listing.BranchMode {
				snap, exists := listing.Branches[id]
				if !exists {
					return false, ErrRollbackDetected
				}
				if previous, hasObs := obs[id]; hasObs {
					if snap.Generation < previous.Generation {
						return false, ErrRollbackDetected
					}
					if snap.Generation == previous.Generation && snap.Digest != previous.Digest {
						return false, ErrIntegrity
					}
					if snap.Generation > previous.Generation {
						obs[id] = snap.observation()
						obsDirty = true
					}
				} else {
					obs[id] = snap.observation()
					obsDirty = true
				}
			}
			row := deviceRow{
				DeviceID:    rec.DeviceID,
				Name:        rec.Name,
				DisplayName: rec.DisplayName,
				SigningKey:  rec.SigningKey,
				WrappingKey: rec.WrappingKey,
				ApprovedBy:  rec.ApprovedBy,
				CreatedAt:   rec.CreatedAt,
			}
			rows[id] = row
			inserts = append(inserts, row)
			progressed = true
		}
		if !progressed {
			break
		}
	}

	revokeIDs := make([]string, 0, len(listing.Index.revocations))
	for id := range listing.Index.revocations {
		revokeIDs = append(revokeIDs, id)
	}
	sort.Strings(revokeIDs)
	for _, targetID := range revokeIDs {
		key := listing.Index.revocations[targetID]
		candidates, err := remote.Fetch(ctx, listing, key)
		if err != nil {
			return false, err
		}
		for _, candidate := range candidates {
			var rec revocationRecord
			if len(candidate.Raw) == 0 || json.Unmarshal(candidate.Raw, &rec) != nil {
				if listing.BranchMode {
					continue
				}
				return false, ErrIntegrity
			}
			revoker, known := rows[rec.RevokedBy]
			if !known || revoker.Revoked {
				continue
			}
			if err := validateRevocationRecord(rec, revoker.SigningKey); err != nil {
				if listing.BranchMode {
					continue
				}
				return false, err
			}
			target, exists := rows[rec.DeviceID]
			if !exists || target.Revoked {
				continue
			}
			if rec.DeviceID == identity.DeviceID && rec.RevokedBy == identity.DeviceID {
				continue
			}
			target.Revoked = true
			target.RevokedAt = rec.RevokedAt
			target.RevokedBy = rec.RevokedBy
			rows[rec.DeviceID] = target
			updates[rec.DeviceID] = target
			break
		}
	}
	selfRevoked := rows[identity.DeviceID].Revoked

	keyringChanged := false
	if !selfRevoked {
		if !listing.BranchMode {
			for _, wrapKey := range listing.Index.wraps {
				kind, epochID, recipientID, _, err := parseSyncRemoteKey(wrapKey)
				if err != nil {
					return false, err
				}
				if kind != "key" || recipientID != identity.DeviceID {
					continue
				}
				wrap, err := fetchKeyWrap(ctx, remote.storeForLegacy(), wrapKey)
				if err != nil {
					return false, err
				}
				sender, known := rows[wrap.SenderDeviceID]
				if !known {
					continue
				}
				if sender.Revoked {
					continue
				}
				if wrap.EpochID != epochID || wrap.RecipientDeviceID != recipientID {
					return false, ErrIntegrity
				}
				senderPub := sender.SigningKey
				if wrap.SenderDeviceID == identity.DeviceID {
					senderPub = base64Encode(selfSigning)
				}
				epochKey, err := unwrapEpochKey(wrap, senderPub, identity)
				if err != nil {
					return false, err
				}
				if existing, exists := keyring[wrap.EpochID]; exists {
					if !bytes.Equal(existing, epochKey) {
						clear(epochKey)
						return false, ErrIntegrity
					}
					clear(epochKey)
					continue
				}
				keyring[wrap.EpochID] = epochKey
				keyringChanged = true
			}
		} else {
			for _, wrapKey := range listing.Index.wraps {
				kind, epochID, recipientID, _, err := parseSyncRemoteKey(wrapKey)
				if err != nil {
					return false, err
				}
				if kind != "key" || recipientID != identity.DeviceID {
					continue
				}
				candidates := listing.Candidates[wrapKey]
				var acceptedKey []byte
				unwrapSuccess := false
				sawValidSigned := false
				for _, candidate := range candidates {
					var wrap keyWrapRecord
					if len(candidate.Raw) == 0 || json.Unmarshal(candidate.Raw, &wrap) != nil {
						continue
					}
					if candidate.Source != wrap.SenderDeviceID {
						continue
					}
					sender, known := rows[wrap.SenderDeviceID]
					if !known || sender.Revoked {
						continue
					}
					if wrap.EpochID != epochID || wrap.RecipientDeviceID != recipientID {
						continue
					}
					senderPub := sender.SigningKey
					if wrap.SenderDeviceID == identity.DeviceID {
						senderPub = base64Encode(selfSigning)
					}
					if err := verifyKeyWrapSignature(wrap, senderPub); err != nil {

						continue
					}
					sawValidSigned = true
					epochKey, err := unwrapEpochKey(wrap, senderPub, identity)
					if err != nil {

						continue
					}
					unwrapSuccess = true
					if existing, exists := keyring[wrap.EpochID]; exists {
						if !bytes.Equal(existing, epochKey) {
							clear(epochKey)
							clear(acceptedKey)
							return false, ErrIntegrity
						}
						clear(epochKey)
						continue
					}
					if acceptedKey == nil {
						acceptedKey = epochKey
					} else if !bytes.Equal(acceptedKey, epochKey) {
						clear(epochKey)
						clear(acceptedKey)
						return false, ErrIntegrity
					} else {
						clear(epochKey)
					}
				}
				if !unwrapSuccess {
					if sawValidSigned {
						return false, ErrIntegrity
					}
					continue
				}
				if acceptedKey != nil {
					keyring[epochID] = acceptedKey
					keyringChanged = true
				}
			}
		}
	}

	needTx := len(inserts) > 0 || len(updates) > 0 || (listing.BranchMode && obsDirty)
	if needTx {
		tx, err := ss.db.BeginTx(ctx, nil)
		if err != nil {
			return false, fmt.Errorf("begin device trust update: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		if len(inserts) > 0 {
			sort.Slice(inserts, func(i, j int) bool { return inserts[i].DeviceID < inserts[j].DeviceID })
			if err := saveDeviceRows(ctx, tx, inserts, true); err != nil {
				return false, err
			}
		}
		if len(updates) > 0 {
			updateList := make([]deviceRow, 0, len(updates))
			for _, row := range updates {
				updateList = append(updateList, row)
			}
			sort.Slice(updateList, func(i, j int) bool { return updateList[i].DeviceID < updateList[j].DeviceID })
			if err := saveDeviceRows(ctx, tx, updateList, false); err != nil {
				return false, err
			}
		}
		if listing.BranchMode {
			if err := saveBranchObservationsTx(ctx, tx, obs); err != nil {
				return false, err
			}
		}
		if err := tx.Commit(); err != nil {
			return false, fmt.Errorf("commit device trust update: %w", err)
		}
	}
	if keyringChanged {
		if err := m.saveKeyring(localKey, keyring); err != nil {
			return false, err
		}
	}

	if !selfRevoked {
		snap, err := m.publishMissingEpochWraps(ctx, remote, listing, rows, identity, keyring)
		if err != nil {
			return false, err
		}
		if snap != nil {
			observed := filterObservedForRows(map[string]branchSnapshot{snap.Owner: *snap}, rows)
			if err := saveObservedBranches(ctx, ss, observed); err != nil {
				return false, err
			}
		}
	}
	return selfRevoked, nil
}

func (r *objectStoreRemote) storeForLegacy() backup.Store { return r.store }

func (r *branchRemote) storeForLegacy() backup.Store {

	return r.store
}

func hasValidKeyWrapCandidate(rows map[string]deviceRow, listing *remoteListing, key string, identity deviceIdentity) bool {
	kind, epochID, recipientID, _, err := parseSyncRemoteKey(key)
	if err != nil || kind != "key" {
		return false
	}
	selfSigning, _ := identity.publicKeys()
	for _, candidate := range listing.Candidates[key] {
		var wrap keyWrapRecord
		if len(candidate.Raw) == 0 || json.Unmarshal(candidate.Raw, &wrap) != nil {
			continue
		}
		if candidate.Source != wrap.SenderDeviceID {
			continue
		}
		sender, known := rows[wrap.SenderDeviceID]
		if !known || sender.Revoked {
			continue
		}
		if wrap.EpochID != epochID || wrap.RecipientDeviceID != recipientID {
			continue
		}
		senderPub := sender.SigningKey
		if wrap.SenderDeviceID == identity.DeviceID {
			senderPub = base64Encode(selfSigning)
		}
		if err := verifyKeyWrapSignature(wrap, senderPub); err != nil {
			continue
		}
		return true
	}
	return false
}

func (m *Manager) publishMissingEpochWraps(ctx context.Context, remote syncRemote, listing *remoteListing, rows map[string]deviceRow, identity deviceIdentity, keyring map[string][]byte) (*branchSnapshot, error) {
	now := m.now().UTC()
	existing := make(map[string]struct{})
	if listing.BranchMode {
		ownObjects := listing.BranchObjects[identity.DeviceID]

		for key := range ownObjects {
			existing[key] = struct{}{}
		}
		for key := range listing.Candidates {
			kind, _, _, _, err := parseSyncRemoteKey(key)
			if err != nil || kind != "key" {
				continue
			}
			if _, skip := existing[key]; skip {
				continue
			}
			if hasValidKeyWrapCandidate(rows, listing, key, identity) {
				existing[key] = struct{}{}
			}
		}
	} else {
		for _, key := range listing.Index.wraps {
			existing[key] = struct{}{}
		}
	}
	epochIDs := make([]string, 0, len(keyring))
	for epochID := range keyring {
		epochIDs = append(epochIDs, epochID)
	}
	sort.Strings(epochIDs)
	recipientIDs := make([]string, 0, len(rows))
	for id, row := range rows {
		if id == identity.DeviceID || row.DeviceID != id || row.Revoked {
			continue
		}
		recipientIDs = append(recipientIDs, id)
	}
	sort.Strings(recipientIDs)
	objects := make([]publishObject, 0)
	for _, epochID := range epochIDs {
		epochKey := keyring[epochID]
		if !validEpochID(epochID) || len(epochKey) != 32 {
			return nil, ErrIntegrity
		}
		for _, recipientID := range recipientIDs {
			recipient := rows[recipientID]
			key := keyWrapObjectKey(epochID, recipientID)
			if _, skip := existing[key]; skip {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			wrap, err := wrapEpochKey(epochID, epochKey, recipientID, recipient.WrappingKey, identity, now)
			if err != nil {
				return nil, err
			}
			raw, err := json.Marshal(wrap)
			if err != nil {
				return nil, ErrInvalidInput
			}
			objects = append(objects, publishObject{Key: key, Raw: raw})
			existing[key] = struct{}{}
		}
	}
	pruneKeys := pruneableInviteKeys(ctx, listing, rows, identity.DeviceID, now)
	if len(objects) == 0 && len(pruneKeys) == 0 {
		return nil, nil
	}
	result, err := remote.Publish(ctx, publishRequest{
		Identity:    identity,
		Objects:     objects,
		AllowCreate: false,
		PruneKeys:   pruneKeys,
		Now:         now,
	})
	if err != nil {
		return nil, err
	}
	if result.Changed && listing.BranchMode && result.Snapshot.Owner != "" {
		snap := result.Snapshot
		return &snap, nil
	}
	return nil, nil
}

func (m *Manager) enrolledRemote(ctx context.Context, cfg Config) (syncRemote, backup.TargetConfig, error) {
	store, target, err := m.targets.OpenSyncTarget(ctx)
	if err != nil {
		if errors.Is(err, backup.ErrNotConfigured) || errors.Is(err, backup.ErrURKMissing) {
			return nil, backup.TargetConfig{}, ErrTargetNotConfigured
		}
		return nil, backup.TargetConfig{}, err
	}
	if targetFingerprint(target) != cfg.TargetFingerprint {
		return nil, backup.TargetConfig{}, ErrTargetChanged
	}
	return newSyncRemote(store, target), target, nil
}

func marshalJSON(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, ErrInvalidInput
	}
	return raw, nil
}

func recordTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
