package e2esync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"changeme/internal/backup"
	"changeme/internal/recordingsync"
)

var (
	ErrRecordingE2ENotConfigured  = errors.New("recording sync requires configured e2e sync")
	ErrRecordingE2EDisabled       = errors.New("recording sync requires enabled e2e sync")
	ErrRecordingTargetUnsupported = errors.New("recording sync target is not supported")
	ErrRecordingDeviceRevoked     = errors.New("recording sync device is revoked")
)

type RecordingBridge struct {
	Store      backup.Store
	Target     backup.TargetConfig
	DeviceID   string
	DeviceName string
	EpochID    string
	EpochKey   []byte
	LocalKey   []byte
	Keyring    map[string][]byte
	Now        time.Time
}

func (m *Manager) WithRecordingBridge(ctx context.Context, fn func(context.Context, *RecordingBridge) error) (err error) {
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
		return ErrRecordingE2ENotConfigured
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return err
	}
	if !configured {
		return ErrRecordingE2ENotConfigured
	}
	if !cfg.Enabled {
		return ErrRecordingE2EDisabled
	}
	store, target, err := m.targets.OpenSyncTarget(ctx)
	if err != nil {
		switch {
		case errors.Is(err, backup.ErrSyncTargetUnsupported):
			return ErrRecordingTargetUnsupported
		case errors.Is(err, backup.ErrNotConfigured), errors.Is(err, backup.ErrURKMissing):
			return ErrRecordingE2ENotConfigured
		default:
			return err
		}
	}
	switch target.Kind {
	case backup.TargetWebDAV, backup.TargetS3, backup.TargetOneDrive,
		backup.TargetGoogleDrive, backup.TargetAliyunDrive, backup.TargetDropbox,
		backup.TargetPan123, backup.TargetYandexDisk:
	default:
		return ErrRecordingTargetUnsupported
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
		return ErrRecordingDeviceRevoked
	}
	remote := newSyncRemote(store, target)
	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return err
	}
	if selfRevoked {
		return ErrRecordingDeviceRevoked
	}
	epochID := currentEpochID(keyring)
	epochKey, ok := keyring[epochID]
	if epochID == "" || !ok || len(epochKey) != 32 {
		return ErrIntegrity
	}
	bridge := &RecordingBridge{
		Store:      store,
		Target:     target,
		DeviceID:   identity.DeviceID,
		DeviceName: selfRow.effectiveName(),
		EpochID:    epochID,
		EpochKey:   append([]byte(nil), epochKey...),
		LocalKey:   append([]byte(nil), localKey...),
		Keyring:    make(map[string][]byte, len(keyring)),
		Now:        m.now().UTC(),
	}
	for id, key := range keyring {
		bridge.Keyring[id] = append([]byte(nil), key...)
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

func (b *RecordingBridge) NewRecordingEngine() (*recordingsync.Engine, error) {
	if b == nil || b.Store == nil || len(b.EpochKey) != 32 {
		return nil, ErrInvalidInput
	}
	opts := recordingsync.DefaultOptions()
	opts.Now = func() time.Time { return b.Now }
	return recordingsync.NewEngine(recordingKeyProvider{bridge: b}, opts)
}

type recordingKeyProvider struct {
	bridge *RecordingBridge
}

var _ recordingsync.KeyProvider = recordingKeyProvider{}

func (p recordingKeyProvider) RecordingKey(ctx context.Context, recordingID string) (string, []byte, error) {
	if p.bridge == nil {
		return "", nil, fmt.Errorf("%w: recording key bridge is not ready", recordingsync.ErrInvalidKey)
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if p.bridge.EpochID == "" || len(p.bridge.EpochKey) != 32 {
		return "", nil, fmt.Errorf("%w: current epoch key is not available", recordingsync.ErrInvalidKey)
	}
	return p.bridge.EpochID, append([]byte(nil), p.bridge.EpochKey...), nil
}

func (p recordingKeyProvider) KeyForEpoch(ctx context.Context, epochID string) ([]byte, error) {
	if p.bridge == nil {
		return nil, fmt.Errorf("%w: recording key bridge is not ready", recordingsync.ErrInvalidKey)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key, ok := p.bridge.Keyring[epochID]
	if !ok || len(key) != 32 {
		return nil, fmt.Errorf("%w: epoch key is not available", recordingsync.ErrInvalidKey)
	}
	return append([]byte(nil), key...), nil
}
