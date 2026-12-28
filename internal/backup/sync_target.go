package backup

import "context"

func (m *Manager) OpenSyncTarget(ctx context.Context) (Store, TargetConfig, error) {
	if m == nil || ctx == nil {
		return nil, TargetConfig{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, TargetConfig{}, err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return nil, TargetConfig{}, err
	}
	defer clear(dek)
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return nil, TargetConfig{}, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, TargetConfig{}, err
	}
	if cfg.Target.Kind == TargetLocal {
		return nil, cfg.Target, ErrSyncTargetUnsupported
	}
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return nil, TargetConfig{}, err
	}
	return store, cfg.Target, nil
}

func SyncTargetFileLimit(kind TargetKind) (int, bool) {
	switch kind {
	case TargetGitHubGist:
		return gistMaxFiles, true
	case TargetGiteeSnippet:
		return maxGiteeFiles, true
	default:
		return 0, false
	}
}
