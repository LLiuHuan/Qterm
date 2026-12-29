package session

import (
	"context"
)

type TerminalOutput struct {
	Output     []byte
	BaseOffset uint64
	NextOffset uint64
	TotalBytes uint64

	Lost bool

	Truncated bool
}

const (
	TerminalOutputDefaultBytes = 16 << 10

	TerminalOutputMaxBytes = 64 << 10
)

func normalizeTerminalOutputLimit(maxBytes int) int {
	if maxBytes <= 0 {
		return TerminalOutputDefaultBytes
	}
	if maxBytes > TerminalOutputMaxBytes {
		return TerminalOutputMaxBytes
	}
	return maxBytes
}

func (h *terminalHub) OutputSnapshot(after uint64, maxBytes int) TerminalOutput {
	if h == nil {
		return TerminalOutput{}
	}
	maxBytes = normalizeTerminalOutputLimit(maxBytes)
	h.mu.Lock()
	defer h.mu.Unlock()

	total := h.historyBytes
	base := total - uint64(len(h.history))
	start := after
	lost := false
	if start == 0 || start < base {
		lost = start != 0 && start != base
		start = base
	} else if start > total {

		lost = true
		start = total
	}
	end := start + uint64(maxBytes)
	if end > total {
		end = total
	}
	if end < start {
		end = start
	}
	output := make([]byte, 0, end-start)
	if end > start && len(h.history) > 0 {
		output = append(output, h.history[start-base:end-base]...)
	}
	return TerminalOutput{
		Output:     output,
		BaseOffset: base,
		NextOffset: end,
		TotalBytes: total,
		Lost:       lost,
		Truncated:  end < total,
	}
}

func (s *managedSession) readTerminalOutput(after uint64, maxBytes int) (TerminalOutput, error) {
	s.mu.RLock()
	terminal := s.terminal
	s.mu.RUnlock()
	if terminal == nil {
		return TerminalOutput{}, ErrSessionTerminalUnsupported
	}
	return terminal.OutputSnapshot(after, maxBytes), nil
}

func (m *SessionManager) ReadTerminalOutput(
	ctx context.Context,
	id string,
	after uint64,
	maxBytes int,
) (TerminalOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	worker, err := m.lookup(ctx, id)
	if err != nil {
		return TerminalOutput{}, err
	}
	return worker.readTerminalOutput(after, maxBytes)
}

func (s *Service) ReadTerminalOutput(
	ctx context.Context,
	id string,
	after uint64,
	maxBytes int,
) (TerminalOutput, error) {
	manager, err := s.Manager()
	if err != nil {
		return TerminalOutput{}, err
	}
	return manager.ReadTerminalOutput(ctx, id, after, maxBytes)
}

func (s *Service) WriteTerminalInput(ctx context.Context, id string, data []byte) error {
	manager, err := s.Manager()
	if err != nil {
		return err
	}
	return manager.WriteTerminalInput(ctx, id, data)
}
