package e2esync

import (
	"context"
	"errors"
	"time"

	"changeme/internal/backup"
)

var (
	ErrHistoryE2ENotConfigured  = errors.New("history sync requires configured e2e sync")
	ErrHistoryE2EDisabled       = errors.New("history sync requires enabled e2e sync")
	ErrHistoryTargetUnsupported = errors.New("history sync target is not supported")
)

type HistoryBridge struct {
	Store       backup.Store
	Target      backup.TargetConfig
	DeviceID    string
	DeviceName  string
	EpochID     string
	EpochKey    []byte
	LocalKey    []byte
	Keyring     map[string][]byte
	DeviceNames map[string]string
	Now         time.Time
}

func (m *Manager) WithHistoryBridge(ctx context.Context, fn func(context.Context, *HistoryBridge) error) (err error) {
	if m == nil || fn == nil || ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	ss, ok, err := m.openStateIfExists(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrHistoryE2ENotConfigured
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return err
	}
	if !configured {
		return ErrHistoryE2ENotConfigured
	}
	if !cfg.Enabled {
		return ErrHistoryE2EDisabled
	}
	store, target, err := m.targets.OpenSyncTarget(ctx)
	if err != nil {
		switch {
		case errors.Is(err, backup.ErrSyncTargetUnsupported):
			return ErrHistoryTargetUnsupported
		case errors.Is(err, backup.ErrNotConfigured), errors.Is(err, backup.ErrURKMissing):
			return ErrHistoryE2ENotConfigured
		default:
			return err
		}
	}
	switch target.Kind {
	case backup.TargetWebDAV, backup.TargetS3, backup.TargetOneDrive,
		backup.TargetGoogleDrive, backup.TargetAliyunDrive, backup.TargetDropbox,
		backup.TargetPan123, backup.TargetYandexDisk:
	default:

		return ErrHistoryTargetUnsupported
	}
	if backup.TargetFingerprint(target) != cfg.TargetFingerprint {
		return ErrTargetChanged
	}
	syncKey, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return err
	}
	defer clear(syncKey)
	defer clear(localKey)
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil {
		return err
	}
	if !ok {
		return ErrIntegrity
	}
	keyring, err := m.loadKeyring(localKey)
	if err != nil {
		return err
	}
	defer clearKeyringCopy(keyring)
	rows, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return err
	}
	selfRow, ok := rows[identity.DeviceID]
	if !ok {
		return ErrIntegrity
	}
	if selfRow.Revoked {
		return ErrDeviceRevoked
	}
	remote := newSyncRemote(store, target)
	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return err
	}
	if selfRevoked {
		return ErrDeviceRevoked
	}
	epochID := currentEpochID(keyring)
	epochKey, ok := keyring[epochID]
	if epochID == "" || !ok || len(epochKey) != 32 {
		return ErrIntegrity
	}
	bridge := &HistoryBridge{
		Store:       store,
		Target:      target,
		DeviceID:    identity.DeviceID,
		DeviceName:  selfRow.effectiveName(),
		EpochID:     epochID,
		EpochKey:    append([]byte(nil), epochKey...),
		LocalKey:    append([]byte(nil), localKey...),
		Keyring:     make(map[string][]byte, len(keyring)),
		DeviceNames: make(map[string]string, len(rows)),
		Now:         m.now().UTC(),
	}
	for id, key := range keyring {
		bridge.Keyring[id] = append([]byte(nil), key...)
	}
	for id, row := range rows {
		bridge.DeviceNames[id] = row.effectiveName()
	}
	defer clear(bridge.EpochKey)
	defer clear(bridge.LocalKey)
	defer func() {
		for id, key := range bridge.Keyring {
			clear(key)
			delete(bridge.Keyring, id)
		}
	}()
	return fn(ctx, bridge)
}
