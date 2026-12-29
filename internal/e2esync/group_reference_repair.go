package e2esync

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
)

func repairDeletedGroupReference(row *primaryRow, rows map[string]*primaryRow, selection syncScopeSelection) ([]byte, string, error) {
	if row == nil || row.Deleted || !selection.hasCollection(row.Collection) {
		return nil, "", nil
	}
	var field string
	groupCollection := collectionGroup
	switch row.Collection {
	case collectionHost:
		if !selection.groups {
			return nil, "", nil
		}
		field = "groupId"
	case collectionGroup:
		field = "parentId"
	case collectionSnippet:
		groupCollection = collectionSnippetGrp
		field = "groupId"
	default:
		return nil, "", nil
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(row.Data, &data); err != nil {
		return nil, "", ErrIntegrity
	}
	raw, exists := data[field]
	if !exists {
		return nil, "", nil
	}
	var groupID string
	if err := json.Unmarshal(raw, &groupID); err != nil {
		return nil, "", ErrIntegrity
	}
	group := rows[recordKey(groupCollection, groupID)]

	if groupID == "" || group == nil || !group.Deleted {
		return nil, "", nil
	}

	if row.Collection == collectionHost {
		data[field] = json.RawMessage(`""`)
		data["group"] = json.RawMessage(`""`)
	} else {
		delete(data, field)
	}
	repaired, err := json.Marshal(data)
	return repaired, group.Key, err
}

func hasUnresolvedRecordConflict(ctx context.Context, tx *sql.Tx, row *primaryRow, pending []conflictRow) (bool, error) {
	for _, conflict := range pending {
		if conflict.RecordKey == row.Key && !vvDominates(row.VV, conflict.VV) {
			return true, nil
		}
	}
	cursor, err := tx.QueryContext(ctx, `SELECT vv FROM conflicts WHERE record_key = ?`, row.Key)
	if err != nil {
		return false, err
	}
	defer cursor.Close()
	for cursor.Next() {
		var raw string
		if err := cursor.Scan(&raw); err != nil {
			return false, err
		}
		vv, err := unmarshalVV(raw)
		if err != nil {
			return false, err
		}
		if !vvDominates(row.VV, vv) {
			return true, nil
		}
	}
	return false, cursor.Err()
}

func groupHierarchyCycleRoots(rows map[string]*primaryRow, selection syncScopeSelection) ([]string, error) {
	if !selection.groups {
		return nil, nil
	}
	parents := make(map[string]string)
	for _, row := range rows {
		if row.Collection != collectionGroup || row.Deleted {
			continue
		}
		var node struct {
			ParentID string `json:"parentId"`
		}
		if err := json.Unmarshal(row.Data, &node); err != nil {
			return nil, ErrIntegrity
		}
		parents[row.RecordID] = node.ParentID
	}
	done := make(map[string]bool, len(parents))
	var roots []string
	for start := range parents {
		path := make([]string, 0)
		inPath := make(map[string]int)
		for id := start; id != "" && !done[id]; id = parents[id] {
			if from, ok := inPath[id]; ok {
				root := id
				for _, member := range path[from:] {
					if member < root {
						root = member
					}
				}
				roots = append(roots, recordKey(collectionGroup, root))
				break
			}
			if _, ok := parents[id]; !ok {
				break
			}
			inPath[id] = len(path)
			path = append(path, id)
		}
		for _, id := range path {
			done[id] = true
		}
	}
	sort.Strings(roots)
	return roots, nil
}
