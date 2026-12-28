package recordingsync

import (
	"fmt"
	"sort"
	"strings"

	"changeme/internal/backup"
)

const (
	RemoteRootPrefix = "qterm-recordings/v1/"

	TombstonePrefix = RemoteRootPrefix + "tombstones/"

	ManifestObjectPrefix = RemoteRootPrefix + "m-"

	ChunkObjectPrefix = RemoteRootPrefix + "c-"

	ManifestObjectSuffix = ".sealed"

	ChunkObjectSuffix = ".bin"

	ManifestFormat = "qterm-recording-manifest/v1"

	TombstoneFormat = "qterm-recording-tombstone/v1"

	JournalFormat = "qterm-recording-journal/v1"
)

func manifestObjectKey(opaqueID string) string {
	return ManifestObjectPrefix + opaqueID + ManifestObjectSuffix
}

func chunkObjectKey(opaqueID string, index int) string {
	return ChunkObjectPrefix + opaqueID + "-" + fmt.Sprintf("%06d", index) + ChunkObjectSuffix
}

func tombstoneObjectKey(opaqueID string) string {
	return TombstonePrefix + opaqueID + ".sealed"
}

func parseManifestObjectKey(key string) (string, bool) {
	if !strings.HasPrefix(key, ManifestObjectPrefix) || !strings.HasSuffix(key, ManifestObjectSuffix) {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(key, ManifestObjectPrefix), ManifestObjectSuffix)
	if !validOpaqueID(id) {
		return "", false
	}
	return id, true
}

func parseTombstoneObjectKey(key string) (string, bool) {
	if !strings.HasPrefix(key, TombstonePrefix) || !strings.HasSuffix(key, ".sealed") {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(key, TombstonePrefix), ".sealed")
	if !validOpaqueID(id) {
		return "", false
	}
	return id, true
}

func parseChunkIndexDigits(digits string) (int, bool) {
	if len(digits) < 6 || len(digits) > 9 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

func parseChunkObjectKey(opaqueID, key string) (int, bool) {
	prefix := ChunkObjectPrefix + opaqueID + "-"
	if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, ChunkObjectSuffix) {
		return 0, false
	}
	digits := key[len(prefix) : len(key)-len(ChunkObjectSuffix)]
	n, ok := parseChunkIndexDigits(digits)
	if !ok || key != chunkObjectKey(opaqueID, n) {
		return 0, false
	}
	return n, true
}

func parseChunkOwnerKey(key string) (opaqueID string, index int, ok bool) {
	if !strings.HasPrefix(key, ChunkObjectPrefix) || !strings.HasSuffix(key, ChunkObjectSuffix) {
		return "", 0, false
	}
	body := key[len(ChunkObjectPrefix) : len(key)-len(ChunkObjectSuffix)]
	dash := strings.LastIndexByte(body, '-')
	if dash <= 0 {
		return "", 0, false
	}
	id := body[:dash]
	if !validOpaqueID(id) {
		return "", 0, false
	}
	idx, ok := parseChunkIndexDigits(body[dash+1:])
	if !ok || key != chunkObjectKey(id, idx) {
		return "", 0, false
	}
	return id, idx, true
}

func cleanupKeys(opaqueID string, objects []backup.ObjectInfo) []string {
	type cleanupItem struct {
		key      string
		isMan    bool
		chunkIdx int
	}
	manifest := manifestObjectKey(opaqueID)
	seen := make(map[string]struct{}, len(objects))
	items := make([]cleanupItem, 0, len(objects))
	for _, obj := range objects {
		key := obj.Key
		if _, dup := seen[key]; dup {
			continue
		}
		if key == manifest {
			seen[key] = struct{}{}
			items = append(items, cleanupItem{key: key, isMan: true})
			continue
		}
		idx, ok := parseChunkObjectKey(opaqueID, key)
		if !ok {
			continue
		}
		seen[key] = struct{}{}
		items = append(items, cleanupItem{key: key, chunkIdx: idx})
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.isMan != b.isMan {
			return a.isMan
		}
		if a.chunkIdx != b.chunkIdx {
			return a.chunkIdx < b.chunkIdx
		}
		return a.key < b.key
	})
	keys := make([]string, len(items))
	for i, item := range items {
		keys[i] = item.key
	}
	return keys
}
