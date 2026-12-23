package backup

import (
	"sort"
	"time"
)

func sortSnapshotInfosDesc(snapshots []SnapshotInfo) {
	sort.SliceStable(snapshots, func(i, j int) bool {
		if snapshots[i].CreatedAt.Equal(snapshots[j].CreatedAt) {
			return snapshots[i].SnapshotID > snapshots[j].SnapshotID
		}
		return snapshots[i].CreatedAt.After(snapshots[j].CreatedAt)
	})
}

func retainedSnapshotIDs(snapshots []SnapshotInfo, retention Retention) map[string]struct{} {
	keep := make(map[string]struct{}, len(snapshots))
	if len(snapshots) == 0 || retention.Keep <= 0 {
		return keep
	}
	ordered := append([]SnapshotInfo(nil), snapshots...)
	sortSnapshotInfosDesc(ordered)
	for i, snap := range ordered {
		if i >= retention.Keep {
			break
		}
		keep[snap.SnapshotID] = struct{}{}
	}
	return keep
}

func expiredSnapshots(snapshots []SnapshotInfo, retention Retention) []SnapshotInfo {
	keep := retainedSnapshotIDs(snapshots, retention)
	expired := make([]SnapshotInfo, 0)
	for _, snap := range snapshots {
		if _, ok := keep[snap.SnapshotID]; !ok {
			expired = append(expired, snap)
		}
	}
	return expired
}

func snapshotsToPrune(snapshots []SnapshotInfo, currentID string, retention Retention, mode BackupMode) []SnapshotInfo {
	keep := retention.Keep
	if normalizeBackupMode(mode) == BackupModeLatest {
		keep = 1
	}
	if keep <= 0 {
		return append([]SnapshotInfo(nil), snapshots...)
	}
	ordered := append([]SnapshotInfo(nil), snapshots...)
	sortSnapshotInfosDesc(ordered)
	retained := make(map[string]struct{}, keep)
	if currentID != "" {
		retained[currentID] = struct{}{}
	}
	for _, snap := range ordered {
		if len(retained) >= keep {
			break
		}
		retained[snap.SnapshotID] = struct{}{}
	}
	prune := make([]SnapshotInfo, 0)
	for _, snap := range ordered {
		if _, ok := retained[snap.SnapshotID]; !ok {
			prune = append(prune, snap)
		}
	}
	return prune
}

func pruneRollbackInfos(snapshots []SnapshotInfo, max int) []SnapshotInfo {
	if max < 1 || len(snapshots) <= max {
		return nil
	}
	ordered := append([]SnapshotInfo(nil), snapshots...)
	sortSnapshotInfosDesc(ordered)
	return ordered[max:]
}

func backoffDuration(failures int) time.Duration {
	if failures <= 1 {
		return 5 * time.Minute
	}
	d := 5 * time.Minute
	for i := 1; i < failures; i++ {
		d *= 2
		if d >= 6*time.Hour {
			return 6 * time.Hour
		}
	}
	return d
}
