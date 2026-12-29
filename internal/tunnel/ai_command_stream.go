package tunnel

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	aiStreamOutputLimit = 2 << 20

	aiStreamOutputDefaultBytes = 16 << 10
	aiStreamOutputMaxBytes     = 64 << 10
	aiStreamStopGrace          = 2 * time.Second
)

type AICommandOutput struct {
	Output     string
	BaseOffset int64
	NextOffset int64
	TotalBytes int64

	Lost bool

	Truncated bool
}

type AICommandStatus struct {
	State    string
	ExitCode *int
}

type AICommandStream struct {
	mu        sync.Mutex
	buf       []byte
	total     int64
	session   *ssh.Session
	done      chan struct{}
	stopped   bool
	waitErr   error
	exitCode  int
	exitOK    bool
	closeOnce sync.Once
	closeErr  error
}

type aiStreamWriter struct{ stream *AICommandStream }

func (w *aiStreamWriter) Write(data []byte) (int, error) {
	w.stream.appendOutput(data)
	return len(data), nil
}

func (s *AICommandStream) appendOutput(data []byte) {
	if len(data) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total += int64(len(data))
	s.buf = append(s.buf, data...)
	if len(s.buf) > aiStreamOutputLimit {
		drop := len(s.buf) - aiStreamOutputLimit

		s.buf = append([]byte(nil), s.buf[drop:]...)
	}
}

func normalizeAIStreamOutputLimit(maxBytes int) int {
	if maxBytes <= 0 {
		return aiStreamOutputDefaultBytes
	}
	if maxBytes > aiStreamOutputMaxBytes {
		return aiStreamOutputMaxBytes
	}
	return maxBytes
}

func (s *AICommandStream) Output(after int64, maxBytes int) AICommandOutput {
	maxBytes = normalizeAIStreamOutputLimit(maxBytes)
	s.mu.Lock()
	defer s.mu.Unlock()

	total := s.total
	base := total - int64(len(s.buf))
	if after < 0 {
		after = 0
	}
	start := after
	lost := false
	if start == 0 || start < base {
		lost = start != 0 && start != base
		start = base
	} else if start > total {
		lost = true
		start = total
	}
	end := start + int64(maxBytes)
	if end > total {
		end = total
	}
	if end < start {
		end = start
	}
	data := append([]byte(nil), s.buf[start-base:end-base]...)
	return AICommandOutput{
		Output:     string(data),
		BaseOffset: base,
		NextOffset: end,
		TotalBytes: total,
		Lost:       lost,
		Truncated:  end < total,
	}
}

func (s *AICommandStream) Status() AICommandStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := AICommandStatus{State: "running"}
	if s.stopped {
		status.State = "cancelled"
	} else if s.exitOK {
		status.State = "completed"
		code := s.exitCode
		status.ExitCode = &code
	} else if s.waitErr != nil {
		status.State = "failed"
	}
	select {
	case <-s.done:
	default:

		status.State = "running"
		status.ExitCode = nil
	}
	return status
}

func (s *AICommandStream) Done() <-chan struct{} { return s.done }

func (s *AICommandStream) OutputLimit() int { return aiStreamOutputLimit }

func (s *AICommandStream) finish(err error) {
	s.mu.Lock()
	if err == nil {
		s.exitOK = true
		s.exitCode = 0
	} else {
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			s.exitOK = true
			s.exitCode = exitErr.ExitStatus()
		} else if !s.stopped {
			s.waitErr = err
		}
	}
	s.mu.Unlock()
	close(s.done)
}

func (s *AICommandStream) Stop() {
	select {
	case <-s.done:
		return
	default:
	}
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	_ = s.session.Signal(ssh.SIGINT)
	go func() {
		select {
		case <-s.done:
		case <-time.After(aiStreamStopGrace):
			_ = s.Close()
		}
	}()
}

func (s *AICommandStream) Close() error {
	s.closeOnce.Do(func() {
		select {
		case <-s.done:
		default:
			s.mu.Lock()
			s.stopped = true
			s.mu.Unlock()
		}
		s.closeErr = s.session.Close()
	})
	return s.closeErr
}

func (c *Connection) StartAICommand(ctx context.Context, command string) (*AICommandStream, error) {
	if c == nil || c.client == nil {
		return nil, errors.New("SSH connection is not ready")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	command, err := validateAICommand(command)
	if err != nil {
		return nil, err
	}
	openCtx, cancelOpen := context.WithTimeout(ctx, 30*time.Second)
	session, err := openCommandChannel(openCtx, c.client)
	cancelOpen()
	if err != nil {
		return nil, err
	}
	stream := &AICommandStream{session: session, done: make(chan struct{})}
	writer := &aiStreamWriter{stream: stream}
	session.Stdout = writer
	session.Stderr = writer
	if err := session.Start(command); err != nil {
		_ = session.Close()
		return nil, err
	}
	go func() { stream.finish(session.Wait()) }()
	go func() {
		select {
		case <-ctx.Done():
			stream.Stop()
		case <-stream.done:
		}
	}()
	return stream, nil
}
