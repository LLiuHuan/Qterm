package memorymaintenance

import (
	"context"
	"errors"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

const (
	DefaultInterval = 30 * time.Minute

	DefaultWindowsThresholdBytes uint64 = 512 * 1024 * 1024
)

var (
	ErrInvalidInterval = errors.New("memory maintenance interval must not be negative")

	ErrNilContext = errors.New("memory maintenance context must not be nil")

	ErrClosed = errors.New("memory maintenance manager is closed")

	ErrRendererMaintenance = errors.New("renderer working-set maintenance failed")
)

type Options struct {
	Interval              time.Duration
	Disabled              bool
	WindowsThresholdBytes uint64
	OnResult              func(Result, error)
}

type Result struct {
	Platform             string `json:"platform"`
	Supported            bool   `json:"supported"`
	TargetedProcesses    int    `json:"targetedProcesses"`
	TrimmedProcesses     int    `json:"trimmedProcesses"`
	GoHeapReleasedBefore uint64 `json:"goHeapReleasedBefore"`
	GoHeapReleasedAfter  uint64 `json:"goHeapReleasedAfter"`
	Errors               int    `json:"errors"`
}

type Manager struct {
	options Options

	lifecycleMu sync.Mutex
	collectMu   sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	started     bool
	closed      bool
}

func NewManager(options Options) (*Manager, error) {
	if options.Interval < 0 {
		return nil, ErrInvalidInterval
	}
	if options.Interval == 0 {
		options.Interval = DefaultInterval
	}
	if options.WindowsThresholdBytes == 0 {
		options.WindowsThresholdBytes = DefaultWindowsThresholdBytes
	}

	return &Manager{options: options}, nil
}

func (m *Manager) Start(ctx context.Context) error {
	if ctx == nil {
		return ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	m.lifecycleMu.Lock()
	if m.closed {
		m.lifecycleMu.Unlock()
		return ErrClosed
	}
	if m.started {
		m.lifecycleMu.Unlock()
		return nil
	}

	childCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done
	m.started = true
	disabled := m.options.Disabled
	interval := m.options.Interval
	m.lifecycleMu.Unlock()

	go m.run(childCtx, done, disabled, interval)
	return nil
}

func (m *Manager) Close() error {
	m.lifecycleMu.Lock()
	if !m.closed {
		m.closed = true
	}
	cancel := m.cancel
	done := m.done
	m.lifecycleMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}

	m.collectMu.Lock()
	m.collectMu.Unlock()
	return nil
}

func (m *Manager) Collect(ctx context.Context) (Result, error) {
	if ctx == nil {
		return Result{}, ErrNilContext
	}

	m.collectMu.Lock()
	defer m.collectMu.Unlock()

	if m.isClosed() {
		return Result{}, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	debug.FreeOSMemory()

	result := Result{
		Platform:             runtime.GOOS,
		GoHeapReleasedBefore: before.HeapReleased,
	}

	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	result.GoHeapReleasedAfter = after.HeapReleased

	if err := ctx.Err(); err != nil {
		result.Errors++
		return result, err
	}

	platformResult := trimRendererWorkingSets(ctx, m.options.WindowsThresholdBytes)
	result.Supported = platformResult.supported
	result.TargetedProcesses = platformResult.targetedProcesses
	result.TrimmedProcesses = platformResult.trimmedProcesses
	result.Errors += platformResult.errors
	if platformResult.err != nil {
		result.Errors++
		return result, platformResult.err
	}
	return result, nil
}

func (m *Manager) run(ctx context.Context, done chan struct{}, disabled bool, interval time.Duration) {
	defer close(done)
	if disabled {
		<-ctx.Done()
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			result, err := m.Collect(ctx)
			m.notify(result, err)
		}
	}
}

func (m *Manager) notify(result Result, err error) {
	callback := m.options.OnResult
	if callback == nil {
		return
	}

	defer func() {
		_ = recover()
	}()
	callback(result, err)
}

func (m *Manager) isClosed() bool {
	m.lifecycleMu.Lock()
	closed := m.closed
	m.lifecycleMu.Unlock()
	return closed
}
