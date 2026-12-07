package update

import (
	"context"
	"errors"
	"log/slog"

	"changeme/internal/errno"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Options struct {
	Repository string

	CurrentVersion string

	APIBaseURL string

	Client *http.Client

	Emit func(Status)

	Now func() time.Time

	TempRoot string

	Portable bool

	Executable func() (string, error)

	GOOS   string
	GOARCH string
}

type Service struct {
	repository     string
	currentVersion string
	apiBase        string
	apiClient      *http.Client
	downloadClient *http.Client
	emit           func(Status)
	now            func() time.Time
	tempRoot       string
	executable     func() (string, error)
	goos           string
	goarch         string

	sleepDownload func(context.Context, time.Duration) error

	mu sync.Mutex

	status Status

	release *Release

	signatureURL string

	checksumURL string
	stagedPath  string
	stagedDir   string

	stagedSHA256 string
	cancel       context.CancelFunc
	busy         bool
	closed       bool

	handoff bool
}

func NewService(options Options) *Service {
	client := options.Client
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()

		transport.Proxy = http.ProxyFromEnvironment
		client = &http.Client{Transport: transport}
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	executable := options.Executable
	if executable == nil {
		executable = os.Executable
	}
	goos := options.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := options.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	apiBase := options.APIBaseURL
	if apiBase == "" {
		apiBase = defaultAPIBase
	}
	tempRoot := options.TempRoot
	if tempRoot == "" {
		tempRoot = os.TempDir()
	}
	service := &Service{
		repository:     strings.Trim(options.Repository, "/"),
		currentVersion: strings.TrimSpace(options.CurrentVersion),
		apiBase:        apiBase,

		apiClient:      &http.Client{Transport: client.Transport, Timeout: 30 * time.Second},
		downloadClient: &http.Client{Transport: downloadTransport(client.Transport)},
		emit:           options.Emit,
		now:            now,
		tempRoot:       tempRoot,
		executable:     executable,
		goos:           goos,
		goarch:         goarch,
		sleepDownload:  sleepContext,
	}
	service.status = Status{State: StateIdle, CurrentVersion: service.currentVersion, Portable: options.Portable}

	if options.Executable == nil {
		if path, err := executable(); err == nil && path != "" {
			cleanupStaleUpdateFiles(path)
		}
	}
	return service
}

func (s *Service) applyCurrentVersion(currentVersion string) {
	version := strings.TrimSpace(currentVersion)
	s.mu.Lock()
	if version == "" {
		version = s.currentVersion
	}
	if version == "" {
		version = "0.0.0"
	}
	s.currentVersion = version
	s.status.CurrentVersion = version
	s.mu.Unlock()
}

func (s *Service) Status() Status {
	if s == nil {
		return Status{State: StateIdle}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status.clone()
}

func (s *Service) Check(ctx context.Context, currentVersion string) (Release, error) {
	if s == nil {
		return Release{}, checkFailed("service")
	}
	if s.repository == "" {
		return Release{}, checkFailed("repository")
	}
	if err := s.beginOperation(checkFailed); err != nil {
		return Release{}, err
	}
	defer s.endOperation()
	s.applyCurrentVersion(currentVersion)

	slog.Info("update check started",
		"event", "update.check.started",
		"current_version", s.currentVersion,
		"repository", s.repository,
	)
	s.setState(StateChecking, func(status *Status) {
		status.MessageKey = ""
		status.SafeDetail = ""
		status.Downloaded = 0
		status.Percent = 0
	})

	payload, err := s.fetchLatestRelease(ctx)
	if err != nil {

		if appErr := errno.Extract(err); appErr != nil && appErr.MessageKey == keyNoRelease {
			slog.Warn("no published release", "event", "update.check.no_release", "repository", s.repository)
			release := Release{NoRelease: true}
			s.mu.Lock()
			s.release = &release
			s.mu.Unlock()
			s.setState(StateNoRelease, func(status *Status) { status.Release = &release })
			return release, nil
		}
		key, detail := errorFields(err)

		slog.Warn("update check request failed",
			"event", "update.check.request_failed",
			"error_key", key,
			"detail", detail,
		)
		s.fail(err)
		return Release{}, err
	}
	remoteVersion := strings.TrimPrefix(payload.TagName, "v")
	comparison, comparable := compareVersions(s.currentVersion, remoteVersion)
	if !comparable {
		err := checkFailed("version")
		slog.Warn("update check version not comparable",
			"event", "update.check.version_invalid",
			"version", remoteVersion,
			"current_version", s.currentVersion,
		)
		s.fail(err)
		return Release{}, err
	}

	asset, hasAsset := pickAsset(payload, s.goos, s.goarch)
	checksum, hasChecksum := pickChecksumAsset(payload)
	signature, hasSignature := pickSignatureAsset(payload)
	release := Release{
		HasUpdate: comparison < 0,
		Version:   remoteVersion,
		Tag:       payload.TagName,
		Name:      payload.Name,
		Notes:     payload.Body,
		PageURL:   payload.HTMLURL,
		Published: payload.PublishedAt,
	}
	if hasAsset {
		release.Asset = Asset{Name: asset.Name, Size: asset.Size, URL: asset.BrowserDownloadURL}
	}

	s.mu.Lock()
	var obsoletePath, obsoleteDir string

	if s.stagedPath != "" && (s.release == nil || s.release.Tag != release.Tag || s.release.Asset != release.Asset || !release.HasUpdate) {
		obsoletePath, obsoleteDir = s.stagedPath, s.stagedDir
		s.stagedPath, s.stagedDir, s.stagedSHA256 = "", "", ""
	}
	s.release = &release

	s.checksumURL = ""
	if hasChecksum {
		s.checksumURL = checksum.BrowserDownloadURL
	}
	s.signatureURL = ""
	if hasSignature {
		s.signatureURL = signature.BrowserDownloadURL
	}
	s.mu.Unlock()
	if obsoletePath != "" {

		_ = os.Remove(obsoletePath)
		_ = os.Remove(obsoleteDir)
	}

	switch {
	case !release.HasUpdate:
		slog.Info("update check finished",
			"event", "update.check.up_to_date",
			"current_version", s.currentVersion,
			"version", remoteVersion,
		)
		s.setState(StateUpToDate, func(status *Status) { status.Release = &release })
		return release, nil
	case !hasAsset:

		err := noAsset(assetNameFor(s.goos, s.goarch))
		slog.Warn("update asset missing for platform",
			"event", "update.check.asset_missing",
			"version", release.Version,
			"asset", assetNameFor(s.goos, s.goarch),
			"error_key", keyNoAsset,
		)
		s.failWith(StateAvailable, err, &release)
		return release, err
	case !hasSignature:

		err := signatureMissing()
		slog.Warn("update release has no checksum signature",
			"event", "update.check.signature_missing",
			"version", release.Version,
			"error_key", keySignatureMissing,
		)
		s.failWith(StateAvailable, err, &release)
		return release, err
	}
	slog.Info("update check finished",
		"event", "update.check.available",
		"version", release.Version,
		"asset", release.Asset.Name,
		"bytes", release.Asset.Size,
	)
	s.setState(StateAvailable, func(status *Status) {
		status.Release = &release
		status.Total = asset.Size
		status.Downloaded = 0
		status.Percent = 0
	})
	return release, nil
}

func (s *Service) Download(ctx context.Context) error {
	if s == nil {
		return downloadFailed("service")
	}
	if err := s.beginOperation(downloadFailed); err != nil {
		return err
	}
	defer s.endOperation()
	s.mu.Lock()
	release := s.release
	stagedPath := s.stagedPath
	stagedDir := s.stagedDir
	expectedSHA256 := s.stagedSHA256
	s.mu.Unlock()
	if release == nil || !release.HasUpdate {
		return downloadFailed("no-release")
	}
	if stagedPath != "" {

		actual, err := fileSHA256(stagedPath)
		if err == nil && expectedSHA256 != "" && strings.EqualFold(actual, expectedSHA256) {
			s.setState(StateReady, nil)
			return nil
		}
		s.mu.Lock()
		s.stagedPath, s.stagedDir, s.stagedSHA256 = "", "", ""
		s.mu.Unlock()
		_ = os.Remove(stagedPath)
		_ = os.Remove(stagedDir)
	}
	if release.Asset.URL == "" {
		return noAsset(assetNameFor(s.goos, s.goarch))
	}

	downloadCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return downloadFailed("closed")
	}
	s.cancel = cancel
	s.mu.Unlock()
	s.setState(StateDownloading, func(status *Status) {
		status.Release = release
		status.Downloaded = 0
		status.Percent = 0
		status.Total = release.Asset.Size
	})
	slog.Info("update download started",
		"event", "update.download.started",
		"version", release.Version,
		"asset", release.Asset.Name,
		"bytes", release.Asset.Size,
	)

	path, checksum, err := s.downloadAsset(downloadCtx, release)
	cancel()
	if err != nil {
		if errors.Is(err, context.Canceled) {

			slog.Warn("update download cancelled", "event", "update.download.cancelled", "version", release.Version)
			s.setState(StateAvailable, func(status *Status) {
				status.Release = release
				status.Downloaded = 0
				status.Percent = 0
				status.MessageKey = keyCancelled
			})
			return nil
		}
		key, detail := errorFields(err)

		slog.Warn("update download failed",
			"event", "update.download.request_failed",
			"version", release.Version,
			"asset", release.Asset.Name,
			"error_key", key,
			"detail", detail,
		)
		s.failWith(StateFailed, err, release)
		return err
	}

	s.mu.Lock()
	s.stagedPath = path
	s.stagedSHA256 = checksum
	s.stagedDir = filepath.Dir(path)
	s.mu.Unlock()
	slog.Info("update download finished",
		"event", "update.download.done",
		"version", release.Version,
		"asset", release.Asset.Name,
		"bytes", release.Asset.Size,
	)
	s.setState(StateReady, func(status *Status) {
		status.Release = release
		status.Downloaded = release.Asset.Size
		status.Total = release.Asset.Size
		status.Percent = 100
	})
	return nil
}

func (s *Service) CheckAndDownload(ctx context.Context, currentVersion string) {
	release, err := s.Check(ctx, currentVersion)
	if err != nil || !release.HasUpdate {
		return
	}
	_ = s.Download(ctx)
}

func (s *Service) Install(ctx context.Context) error {
	if s == nil {
		return installFailed("service")
	}
	if err := s.beginOperation(installFailed); err != nil {
		return err
	}
	defer s.endOperation()
	s.mu.Lock()
	stagedPath := s.stagedPath
	release := s.release
	s.mu.Unlock()
	if stagedPath == "" || release == nil || !release.HasUpdate {
		slog.Warn("update install without staged archive", "event", "update.install.not_staged")
		return installFailed("not-staged")
	}
	executable, err := s.executable()
	if err != nil {
		wrapped := installFailed("executable")
		slog.Warn("update install cannot resolve executable",
			"event", "update.install.executable_failed",
			"error", err,
		)
		s.failWith(StateFailed, wrapped, release)
		return wrapped
	}
	slog.Info("update install started",
		"event", "update.install.started",
		"version", release.Version,
		"target", executable,
	)
	s.setState(StateInstalling, func(status *Status) { status.Release = release })
	if err := s.launchReplacer(ctx, stagedPath, executable); err != nil {

		if errors.Is(err, ErrRelaunchFailed) {
			s.setState(StateRestartRequired, func(status *Status) { status.Release = release })
			slog.Warn("update installed but relaunch failed",
				"event", "update.install.restart_required",
				"version", release.Version,
				"target", executable,
				"error", err,
			)
			return nil
		}
		key, detail := errorFields(err)

		slog.Warn("update install handoff failed",
			"event", "update.install.handoff_failed",
			"version", release.Version,
			"target", executable,
			"error_key", key,
			"detail", detail,
		)
		s.failWith(StateFailed, err, release)
		return err
	}

	s.mu.Lock()
	s.handoff = true
	s.mu.Unlock()
	slog.Info("update install handed off",
		"event", "update.install.handoff",
		"version", release.Version,
		"target", executable,
	)
	return nil
}

func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	dir := s.stagedDir
	handoff := s.handoff
	busy := s.busy
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	if dir != "" && !handoff && !busy {
		_ = os.RemoveAll(dir)
	}
	return nil
}

func (s *Service) beginOperation(failure func(string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return failure("closed")
	}
	if s.busy {
		return failure("busy")
	}
	s.busy = true
	return nil
}

func (s *Service) endOperation() {
	s.mu.Lock()
	s.busy = false
	s.cancel = nil
	dir := ""
	if s.closed && !s.handoff {
		dir = s.stagedDir
	}
	s.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (s *Service) setState(state State, mutate func(status *Status)) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.status.State = state
	s.status.CurrentVersion = s.currentVersion
	if s.release != nil && s.status.Release == nil {
		release := *s.release
		s.status.Release = &release
	}
	if mutate != nil {
		mutate(&s.status)
	}
	snapshot := s.status.clone()
	emit := s.emit
	s.mu.Unlock()
	if emit != nil {
		emit(snapshot)
	}
}

func (s *Service) fail(err error) {
	s.failWith(StateFailed, err, nil)
}

func (s *Service) failWith(state State, err error, release *Release) {
	messageKey, detail := errorFields(err)
	s.setState(state, func(status *Status) {
		if release != nil {
			copied := *release
			status.Release = &copied
		}
		status.MessageKey = messageKey
		status.SafeDetail = detail
		status.Downloaded = 0
		status.Percent = 0
	})
}

func errorFields(err error) (string, string) {
	if err == nil {
		return "", ""
	}
	if extracted := errno.Extract(err); extracted != nil {
		return extracted.MessageKey, extracted.SafeDetail
	}
	return keyCheckFailed, ""
}
