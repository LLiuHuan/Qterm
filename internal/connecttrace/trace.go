package connecttrace

import (
	"context"
	"time"
)

type Stage string

const (
	StageSession Stage = "session"

	StageRoute Stage = "route"

	StageProxy Stage = "proxy"

	StageTCP Stage = "tcp"

	StageHostKey Stage = "hostkey"

	StageAuth Stage = "auth"

	StagePTY Stage = "pty"

	StageShell Stage = "shell"

	StageSFTP Stage = "sftp"
)

type Status string

const (
	StatusStarted Status = "started"

	StatusOK Status = "ok"

	StatusFailed Status = "failed"

	StatusWaiting Status = "waiting"

	StatusSkipped Status = "skipped"
)

type Event struct {
	SessionID string `json:"sessionId"`

	Seq int `json:"seq"`

	At     int64  `json:"at"`
	Stage  Stage  `json:"stage"`
	Status Status `json:"status"`

	HopIndex int `json:"hopIndex"`

	Label string `json:"label,omitempty"`

	Detail string `json:"detail,omitempty"`

	DurationMS int64 `json:"durationMs,omitempty"`
}

type Tracer interface {
	Record(Event)
}

type contextKey struct{}

func With(ctx context.Context, tracer Tracer) context.Context {
	if ctx == nil || tracer == nil {
		return ctx
	}
	return context.WithValue(ctx, contextKey{}, tracer)
}

func From(ctx context.Context) Tracer {
	if ctx == nil {
		return nil
	}
	tracer, _ := ctx.Value(contextKey{}).(Tracer)
	return tracer
}

type phaseKey struct{}

func WithPhase(ctx context.Context, phase string) context.Context {
	if ctx == nil || phase == "" {
		return ctx
	}
	return context.WithValue(ctx, phaseKey{}, phase)
}

func PhaseFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	phase, _ := ctx.Value(phaseKey{}).(string)
	return phase
}

func withPhaseDetail(ctx context.Context, detail string) string {
	phase := PhaseFrom(ctx)
	if phase == "" {
		return detail
	}
	if detail == "" {
		return phase
	}
	return phase + " · " + detail
}

type hopKey struct{}

type Hop struct {
	Index int
	Label string
}

func WithHop(ctx context.Context, index int, label string) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, hopKey{}, Hop{Index: index, Label: label})
}

func HopFrom(ctx context.Context) Hop {
	if ctx == nil {
		return Hop{}
	}
	hop, _ := ctx.Value(hopKey{}).(Hop)
	return hop
}

type Step struct {
	tracer    Tracer
	event     Event
	startedAt time.Time
	phase     string
	active    bool
}

func Begin(ctx context.Context, stage Stage, hopIndex int, label string) Step {
	return BeginWith(ctx, stage, hopIndex, label, "")
}

func BeginWith(ctx context.Context, stage Stage, hopIndex int, label, detail string) Step {
	tracer := From(ctx)
	if tracer == nil {
		return Step{}
	}
	startedAt := time.Now()
	event := Event{
		Stage:    stage,
		Status:   StatusStarted,
		HopIndex: hopIndex,
		Label:    label,
		Detail:   withPhaseDetail(ctx, detail),
	}
	tracer.Record(withTime(event, startedAt))
	return Step{tracer: tracer, event: event, startedAt: startedAt, phase: PhaseFrom(ctx), active: true}
}

func (s Step) End(status Status, detail string) {
	if !s.active {
		return
	}
	event := s.event
	event.Status = status
	event.Detail = detail
	if s.phase != "" {
		switch {
		case event.Detail != "":
			event.Detail = s.phase + " · " + event.Detail
		case status == StatusOK:
			event.Detail = s.phase + "通过"
		case status == StatusFailed:
			event.Detail = s.phase + "失败"
		default:
			event.Detail = s.phase
		}
	}
	event.DurationMS = time.Since(s.startedAt).Milliseconds()
	s.tracer.Record(withTime(event, time.Now()))
}

func (s Step) OK(detail string) { s.End(StatusOK, detail) }

func (s Step) Failed(detail string) { s.End(StatusFailed, detail) }

func Mark(ctx context.Context, stage Stage, status Status, hopIndex int, label, detail string) {
	tracer := From(ctx)
	if tracer == nil {
		return
	}
	tracer.Record(withTime(Event{
		Stage:    stage,
		Status:   status,
		HopIndex: hopIndex,
		Label:    label,
		Detail:   withPhaseDetail(ctx, detail),
	}, time.Now()))
}

func withTime(event Event, at time.Time) Event {
	event.At = at.UnixMilli()
	return event
}
