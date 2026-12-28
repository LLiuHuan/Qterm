package historysync

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

func cloneRecord(r record) record {
	return record{ID: r.ID, HostID: r.HostID, StartedAt: r.StartedAt, Fields: cloneFields(r.Fields)}
}

func cloneStoredRecord(r *storedRecord) *storedRecord {
	if r == nil {
		return nil
	}
	out := &storedRecord{ID: r.ID, Deleted: r.Deleted, Hidden: r.Hidden, HLC: r.HLC, UpdatedAt: r.UpdatedAt}
	if r.Record != nil {
		rec := cloneRecord(*r.Record)
		out.Record = &rec
	}
	out.Stamps = cloneStamps(r.Stamps)
	out.VV = cloneVV(r.VV)
	return out
}

func cloneStamp(s fieldStamp) fieldStamp {
	return fieldStamp{HLC: s.HLC, Origin: s.Origin, Seq: s.Seq, Version: cloneVV(s.Version)}
}

func newConflictID(origin string, seq uint64, recordID string) string {
	sum := sha256.Sum256([]byte("qterm-history-conflict/v1\x00" + origin + "\x00" + recordTag(recordID) + "\x00" + uintString(seq)))
	return conflictPrefix + hex.EncodeToString(sum[:12])
}

func uintString(v uint64) string {

	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
}

func makeConflict(fields []string, remote *record, remoteStamps map[string]fieldStamp, primary *storedRecord, deviceName string, env opEnvelope, now time.Time) *historyConflict {
	if deviceName == "" {
		deviceName = "其他设备"
	}
	var remoteCopy *record
	if remote != nil {
		rec := cloneRecord(*remote)
		remoteCopy = &rec
	}
	return &historyConflict{
		ID:          newConflictID(env.Origin, env.Seq, primary.ID),
		RecordID:    primary.ID,
		Fields:      append([]string(nil), fields...),
		Remote:      remoteCopy,
		RemoteStamp: cloneStamps(remoteStamps),
		Primary:     cloneStoredRecord(primary),
		DeviceName:  deviceName,
		HLC:         env.HLC,
		Origin:      env.Origin,
		Seq:         env.Seq,
		At:          now,
	}
}

func mergeIncoming(records map[string]*storedRecord, env opEnvelope, pt opPlaintext, deviceName string, now time.Time) ([]*historyConflict, error) {
	recordID := pt.ID
	local := records[recordID]
	incoming := cloneVV(env.Version)

	if local == nil {
		if pt.Deleted {
			records[recordID] = &storedRecord{ID: recordID, Deleted: true, VV: incoming, HLC: env.HLC, UpdatedAt: now}
			return nil, nil
		}
		rec := cloneRecord(*pt.Record)
		records[recordID] = &storedRecord{
			ID:        recordID,
			Record:    &rec,
			Stamps:    cloneStamps(pt.Stamps),
			VV:        incoming,
			HLC:       env.HLC,
			UpdatedAt: now,
		}
		return nil, nil
	}

	if local.Record != nil && pt.Record != nil &&
		(local.Record.HostID != pt.Record.HostID || local.Record.StartedAt != pt.Record.StartedAt) {

		return nil, ErrIntegrity
	}

	if local.Deleted {
		if pt.Deleted {
			local.VV = vvUnion(local.VV, incoming)
			local.HLC = maxU64(local.HLC, env.HLC)
			return nil, nil
		}
		if vvDominates(incoming, local.VV) {
			rec := cloneRecord(*pt.Record)
			local.Record = &rec
			local.Stamps = cloneStamps(pt.Stamps)
			local.VV = incoming
			local.HLC = env.HLC
			local.Deleted = false
			local.Hidden = false
			local.UpdatedAt = now
			return nil, nil
		}
		if vvDominates(local.VV, incoming) || vvEqual(local.VV, incoming) {
			return nil, nil
		}

		conflict := makeConflict(historyFieldNames, pt.Record, pt.Stamps, local, deviceName, env, now)
		local.VV = vvUnion(local.VV, incoming)
		local.HLC = maxU64(local.HLC, env.HLC)
		return []*historyConflict{conflict}, nil
	}

	if pt.Deleted {
		if vvDominates(incoming, local.VV) {
			local.Deleted = true
			local.Record = nil
			local.Stamps = nil
			local.Hidden = false
			local.VV = incoming
			local.HLC = env.HLC
			local.UpdatedAt = now
			return nil, nil
		}
		if vvDominates(local.VV, incoming) || vvEqual(local.VV, incoming) {
			return nil, nil
		}

		conflict := makeConflict(historyFieldNames, nil, nil, local, deviceName, env, now)
		local.VV = vvUnion(local.VV, incoming)
		local.HLC = maxU64(local.HLC, env.HLC)
		return []*historyConflict{conflict}, nil
	}

	if local.Record == nil || len(local.Stamps) != len(historyFieldNames) {
		return nil, ErrIntegrity
	}

	var conflictFields []string
	changed := false
	for _, field := range historyFieldNames {
		inValue := pt.Record.Fields[field]
		inStamp := pt.Stamps[field]
		curValue := local.Record.Fields[field]
		curStamp, ok := local.Stamps[field]
		if !ok {
			return nil, ErrIntegrity
		}
		switch {
		case vvDominates(inStamp.Version, curStamp.Version):
			if inValue != curValue {
				local.Record.Fields[field] = inValue
				changed = true
			}
			local.Stamps[field] = cloneStamp(inStamp)
		case vvDominates(curStamp.Version, inStamp.Version):

		case vvEqual(curStamp.Version, inStamp.Version):
			if inValue != curValue {

				conflictFields = append(conflictFields, field)
			}
		default:
			if inValue != curValue {
				conflictFields = append(conflictFields, field)
			} else if vvDominates(inStamp.Version, curStamp.Version) {
				local.Stamps[field] = cloneStamp(inStamp)
			}
		}
	}
	local.VV = vvUnion(local.VV, incoming)
	local.HLC = maxU64(local.HLC, env.HLC)
	if changed {
		local.UpdatedAt = now
	}
	if len(conflictFields) > 0 {
		conflict := makeConflict(conflictFields, pt.Record, pt.Stamps, local, deviceName, env, now)
		return []*historyConflict{conflict}, nil
	}
	return nil, nil
}

func maxU64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

func conflictFieldsForInfo(fields []string) []string {
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		switch field {
		case "hostName":
			out = append(out, "主机名")
		case "address":
			out = append(out, "地址")
		case "endedAt":
			out = append(out, "结束时间")
		case "status":
			out = append(out, "状态")
		case "errorKey":
			out = append(out, "错误")
		case "note":
			out = append(out, "备注")
		case "archived":
			out = append(out, "归档")
		default:
			out = append(out, "其他")
		}
	}
	return out
}
