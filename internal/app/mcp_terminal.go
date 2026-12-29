package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
	"time"

	"changeme/internal/cliapi"
	"changeme/internal/errno"
	"changeme/internal/session"
	"changeme/internal/tunnel"
)

const terminalJobRetention = 10 * time.Minute

type terminalJob struct {
	id        string
	sessionID string
	command   string
	startedAt time.Time
	finished  time.Time
	stream    *tunnel.AICommandStream
	cancel    context.CancelFunc
}

type terminalJobManager struct {
	sessions *session.Service
	now      func() time.Time

	mu   sync.Mutex
	jobs map[string]*terminalJob
}

func newTerminalJobManager(sessions *session.Service) *terminalJobManager {
	return &terminalJobManager{
		sessions: sessions,
		now:      time.Now,
		jobs:     make(map[string]*terminalJob),
	}
}

func newTerminalJobID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {

		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(raw[:])
}

func formatTerminalJobTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

var _ cliapi.TerminalManager = (*terminalJobManager)(nil)

func (m *terminalJobManager) ReadTerminalOutput(
	ctx context.Context,
	sessionID string,
	after uint64,
	maxBytes int,
) (cliapi.TerminalOutput, error) {
	output, err := m.sessions.ReadTerminalOutput(ctx, sessionID, after, maxBytes)
	if err != nil {
		if errors.Is(err, session.ErrSessionTerminalUnsupported) {
			return cliapi.TerminalOutput{}, errno.New(errno.CodeUnsupported, "session.terminal.unsupported", "")
		}
		return cliapi.TerminalOutput{}, err
	}
	return cliapi.TerminalOutput{
		Output:     string(output.Output),
		BaseOffset: output.BaseOffset,
		NextOffset: output.NextOffset,
		TotalBytes: output.TotalBytes,
		Lost:       output.Lost,
		Truncated:  output.Truncated,
	}, nil
}

func (m *terminalJobManager) WriteTerminalInput(
	ctx context.Context,
	sessionID string,
	data []byte,
) error {
	if err := m.sessions.WriteTerminalInput(ctx, sessionID, data); err != nil {
		if errors.Is(err, session.ErrSessionTerminalUnsupported) {
			return errno.New(errno.CodeUnsupported, "session.terminal.unsupported", "")
		}
		return err
	}
	return nil
}

func (m *terminalJobManager) terminalJobViewLocked(job *terminalJob) cliapi.TerminalJob {
	status := job.stream.Status()
	now := m.now()
	if status.State != "running" && job.finished.IsZero() {
		job.finished = now
	}
	view := cliapi.TerminalJob{
		ID:         job.id,
		SessionID:  job.sessionID,
		Command:    job.command,
		State:      status.State,
		ExitCode:   status.ExitCode,
		StartedAt:  formatTerminalJobTime(job.startedAt),
		FinishedAt: formatTerminalJobTime(job.finished),
	}
	return view
}

func (m *terminalJobManager) expireLocked(now time.Time) {
	for id, job := range m.jobs {
		if job.finished.IsZero() {
			if job.stream.Status().State == "running" {
				continue
			}
			job.finished = now
		}
		if now.Sub(job.finished) < terminalJobRetention {
			continue
		}
		job.cancel()
		_ = job.stream.Close()
		delete(m.jobs, id)
	}
}

func (m *terminalJobManager) StartTerminalJob(
	ctx context.Context,
	sessionID string,
	command string,
) (cliapi.TerminalJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.expireLocked(now)
	for _, job := range m.jobs {
		if job.sessionID == sessionID && job.stream.Status().State == "running" {
			return cliapi.TerminalJob{}, errno.New(errno.CodeInvalidArg, "session.terminal.job_running", "")
		}
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	stream, err := m.sessions.StartAICommand(jobCtx, sessionID, command)
	if err != nil {
		cancel()
		if errors.Is(err, session.ErrAIBackgroundUnsupported) {
			return cliapi.TerminalJob{}, errno.New(errno.CodeUnsupported, "session.terminal.unsupported", "")
		}
		return cliapi.TerminalJob{}, err
	}
	job := &terminalJob{
		id:        newTerminalJobID(),
		sessionID: sessionID,
		command:   command,
		startedAt: now,
		stream:    stream,
		cancel:    cancel,
	}
	m.jobs[job.id] = job
	return m.terminalJobViewLocked(job), nil
}

func (m *terminalJobManager) ListTerminalJobs(ctx context.Context) ([]cliapi.TerminalJob, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.expireLocked(now)
	jobs := make([]cliapi.TerminalJob, 0, len(m.jobs))
	for _, job := range m.jobs {
		jobs = append(jobs, m.terminalJobViewLocked(job))
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].StartedAt == jobs[j].StartedAt {
			return jobs[i].ID < jobs[j].ID
		}
		return jobs[i].StartedAt < jobs[j].StartedAt
	})
	return jobs, nil
}

func (m *terminalJobManager) TerminalJobPoll(
	ctx context.Context,
	jobID string,
	after int64,
	maxBytes int,
) (cliapi.TerminalJobPoll, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.expireLocked(now)
	job, ok := m.jobs[jobID]
	if !ok {
		return cliapi.TerminalJobPoll{}, errno.New(errno.CodeNotFound, "session.terminal.job_not_found", "")
	}
	output := job.stream.Output(after, maxBytes)
	return cliapi.TerminalJobPoll{
		Job:        m.terminalJobViewLocked(job),
		Output:     output.Output,
		BaseOffset: output.BaseOffset,
		NextOffset: output.NextOffset,
		TotalBytes: output.TotalBytes,
		Lost:       output.Lost,
		Truncated:  output.Truncated,
	}, nil
}

func (m *terminalJobManager) StopTerminalJob(ctx context.Context, jobID string) (cliapi.TerminalJob, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now())
	job, ok := m.jobs[jobID]
	if !ok {
		return cliapi.TerminalJob{}, errno.New(errno.CodeNotFound, "session.terminal.job_not_found", "")
	}
	job.stream.Stop()
	return m.terminalJobViewLocked(job), nil
}

func (m *terminalJobManager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	jobs := make([]*terminalJob, 0, len(m.jobs))
	for id, job := range m.jobs {
		jobs = append(jobs, job)
		delete(m.jobs, id)
	}
	m.mu.Unlock()
	for _, job := range jobs {
		job.cancel()
		_ = job.stream.Close()
	}
}
