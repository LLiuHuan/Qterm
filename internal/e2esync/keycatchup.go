package e2esync

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"sort"
)

func checkInviteFreshness(ctx context.Context, remote syncRemote, listing *remoteListing, inviter deviceRecord, invitee deviceRecord, keyring map[string][]byte, pairID string, pendingResume bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	index := &listing.Index
	remoteRecords := make(map[string]deviceRecord)
	if listing.BranchMode {
		for owner, rec := range listing.BranchDevices {
			if _, hasBranch := listing.Branches[owner]; !hasBranch {
				return ErrIntegrity
			}
			if rec.DeviceID != owner || rec.Format != deviceRecordFormat {
				continue
			}
			remoteRecords[owner] = rec
		}
	} else {
		remoteIDs := make([]string, 0, len(index.devices))
		for id := range index.devices {
			remoteIDs = append(remoteIDs, id)
		}
		sort.Strings(remoteIDs)
		for _, id := range remoteIDs {
			rec, found, err := remoteDeviceRecord(ctx, remote, listing, id)
			if err != nil {

				if id == inviter.DeviceID {
					return ErrInviteExpired
				}
				continue
			}
			if found {
				remoteRecords[id] = rec
			}
		}
	}
	current, found := remoteRecords[inviter.DeviceID]
	if !found || !sameDeviceApproval(current, inviter) ||
		(inviter.DisplayName != "" && (current.DisplayName != inviter.DisplayName || current.DisplayNameSignature != inviter.DisplayNameSignature)) {

		return ErrInviteExpired
	}

	rows := map[string]deviceRecord{inviter.DeviceID: inviter}
	anchor := inviter
	for anchor.ApprovedBy != anchor.DeviceID {
		if err := ctx.Err(); err != nil {
			return err
		}
		approver, ok := remoteRecords[anchor.ApprovedBy]
		if !ok {
			return ErrInviteExpired
		}
		if _, seen := rows[approver.DeviceID]; seen {
			return ErrInviteExpired
		}
		if err := validateDeviceRecordShape(approver); err != nil {
			return ErrInviteExpired
		}
		if err := verifyDeviceRecord(anchor, approver.SigningKey); err != nil {
			return ErrInviteExpired
		}
		rows[approver.DeviceID] = approver
		anchor = approver
	}
	if err := verifyDeviceRecord(anchor, anchor.SigningKey); err != nil {
		return ErrInviteExpired
	}

	for {
		progressed := false
		for id, rec := range remoteRecords {
			if _, known := rows[id]; known {
				continue
			}
			approver, ok := rows[rec.ApprovedBy]
			if !ok {
				continue
			}
			if err := validateDeviceRecordShape(rec); err != nil {
				continue
			}
			if err := verifyDeviceRecord(rec, approver.SigningKey); err != nil {
				continue
			}
			rows[id] = rec
			progressed = true
		}
		if !progressed {
			break
		}
	}

	revoked := make(map[string]bool)
	revokeIDs := make([]string, 0, len(index.revocations))
	for id := range index.revocations {
		revokeIDs = append(revokeIDs, id)
	}
	sort.Strings(revokeIDs)
	for _, targetID := range revokeIDs {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidates, err := remote.Fetch(ctx, listing, index.revocations[targetID])
		if err != nil {
			continue
		}
		for _, candidate := range candidates {
			var rec revocationRecord
			if len(candidate.Raw) == 0 || json.Unmarshal(candidate.Raw, &rec) != nil {
				continue
			}
			revokerKey := ""
			if row, ok := rows[rec.RevokedBy]; ok {
				revokerKey = row.SigningKey
			} else if remoteRec, ok := remoteRecords[rec.RevokedBy]; ok {
				if err := validateDeviceRecordShape(remoteRec); err == nil {
					revokerKey = remoteRec.SigningKey
				}
			}
			if revokerKey == "" {
				continue
			}
			if err := validateRevocationRecord(rec, revokerKey); err != nil {
				continue
			}
			if rec.DeviceID == inviter.DeviceID || rec.DeviceID == invitee.DeviceID {
				return ErrInviteExpired
			}
			if _, known := rows[rec.DeviceID]; known {
				if revoker, ok := rows[rec.RevokedBy]; ok && !revoked[rec.RevokedBy] && revoker.SigningKey == revokerKey {
					revoked[rec.DeviceID] = true
				}
			}
		}
	}

	inviteMax := currentEpochID(keyring)
	for _, wrapKey := range index.wraps {
		if err := ctx.Err(); err != nil {
			return err
		}
		kind, epochID, recipientID, _, err := parseSyncRemoteKey(wrapKey)
		if err != nil || kind != "key" || epochID <= inviteMax {
			continue
		}
		if !listing.BranchMode {
			wrap, err := fetchKeyWrap(ctx, remote.storeForLegacy(), wrapKey)
			if err != nil {
				continue
			}
			if validateKeyWrapShape(wrap) != nil {
				continue
			}
			if wrap.EpochID != epochID || wrap.RecipientDeviceID != recipientID {
				continue
			}
			sender, senderKnown := rows[wrap.SenderDeviceID]
			_, recipientKnown := rows[wrap.RecipientDeviceID]
			if !senderKnown || !recipientKnown || revoked[wrap.SenderDeviceID] || revoked[wrap.RecipientDeviceID] {
				continue
			}
			if err := verifyKeyWrapSignature(wrap, sender.SigningKey); err != nil {
				continue
			}
			return ErrInviteExpired
		}
		for _, candidate := range listing.Candidates[wrapKey] {
			var wrap keyWrapRecord
			if len(candidate.Raw) == 0 || json.Unmarshal(candidate.Raw, &wrap) != nil {
				continue
			}

			if candidate.Source != wrap.SenderDeviceID {
				continue
			}
			if validateKeyWrapShape(wrap) != nil {
				continue
			}
			if wrap.EpochID != epochID || wrap.RecipientDeviceID != recipientID {
				continue
			}
			sender, senderKnown := rows[wrap.SenderDeviceID]
			_, recipientKnown := rows[wrap.RecipientDeviceID]
			if !senderKnown || !recipientKnown || revoked[wrap.SenderDeviceID] || revoked[wrap.RecipientDeviceID] {
				continue
			}
			if err := verifyKeyWrapSignature(wrap, sender.SigningKey); err != nil {
				continue
			}
			return ErrInviteExpired
		}
	}

	if listing.BranchMode {
		usedKey := inviteUsedObjectKey(pairID)
		for _, candidate := range listing.Candidates[usedKey] {
			var rec inviteUsedRecord
			decodeErr := error(nil)
			if len(candidate.Raw) == 0 || len(candidate.Raw) > storeObjectSizeLimit() {
				decodeErr = ErrIntegrity
			} else if err := json.Unmarshal(candidate.Raw, &rec); err != nil {
				decodeErr = ErrIntegrity
			}
			owner := candidate.Source
			row, knownSource := rows[owner]
			trusted := knownSource && row.DeviceID == owner && row.SigningKey != "" && !revoked[owner]
			if !trusted {

				continue
			}
			if decodeErr != nil || rec.Format != inviteUsedFormat || rec.DeviceID != owner || rec.PairID != pairID {
				return ErrIntegrity
			}
			if rec.InviterDeviceID != inviter.DeviceID {
				return ErrIntegrity
			}
			if err := verifyInviteUsedRecord(rec, row.SigningKey); err != nil {
				return ErrIntegrity
			}
			if rec.DeviceID != invitee.DeviceID || !pendingResume {
				return ErrInviteUnavailable
			}
		}
	}
	return nil
}

func verifyKeyWrapSignature(rec keyWrapRecord, senderSigningPublic string) error {
	if err := validateKeyWrapShape(rec); err != nil {
		return err
	}
	pub, err := signingPublicKey(senderSigningPublic)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(rec.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrIntegrity
	}
	if !ed25519.Verify(pub, []byte(canonicalKeyWrapFields(rec)), sig) {
		return ErrIntegrity
	}
	return nil
}
