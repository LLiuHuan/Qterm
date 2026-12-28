package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"changeme/internal/ai"
	"changeme/internal/errno"
	"changeme/internal/model"
)

type automationTimerObservation struct {
	ID           string    `json:"id"`
	Message      string    `json:"message"`
	FireAt       time.Time `json:"fire_at"`
	RemainingSec int       `json:"remaining_seconds"`
	Repeat       string    `json:"repeat,omitempty"`
	TimeOfDay    string    `json:"time_of_day,omitempty"`
}

type automationTimersObservation struct {
	Timers []automationTimerObservation `json:"timers"`
	Total  int                          `json:"total"`
}

type automationWatchObservation struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	HostID      string    `json:"host_id,omitempty"`
	HostName    string    `json:"host_name,omitempty"`
	HostAddress string    `json:"host_address,omitempty"`
	Pattern     string    `json:"pattern"`
	Label       string    `json:"label,omitempty"`
	Continuous  bool      `json:"continuous,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type automationWatchesObservation struct {
	Watches []automationWatchObservation `json:"watches"`
	Total   int                          `json:"total"`
}

func (executor sessionAgentExecutor) executeAutomationTool(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	if executor.service == nil {
		return ai.StepResult{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	switch request.Kind {
	case ai.StepKindScheduleTimer:
		return executor.scheduleAutomationTimer(ctx, request)
	case ai.StepKindListTimers:
		return executor.listAutomationTimers(ctx, request)
	case ai.StepKindCancelTimer:
		return executor.cancelAutomationTimer(ctx, request)
	case ai.StepKindWatchTerminalOutput:
		return executor.watchAutomationTerminal(ctx, request)
	case ai.StepKindListTerminalWatches:
		return executor.listAutomationWatches(request)
	case ai.StepKindCancelTerminalWatch:
		return executor.cancelAutomationWatch(request)
	default:
		return ai.StepResult{}, ai.ErrCapabilityUnavailable
	}
}

func (executor sessionAgentExecutor) scheduleAutomationTimer(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		AfterSeconds int    `json:"after_seconds"`
		Message      string `json:"message"`
		Repeat       string `json:"repeat"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	timer, err := executor.service.createAITimer(ctx, model.AITimerInput{AfterSeconds: args.AfterSeconds, Message: args.Message, Repeat: args.Repeat})
	if err != nil {
		return ai.StepResult{}, err
	}
	remaining := int(time.Until(timer.FireAt).Seconds())
	if remaining < 0 {
		remaining = 0
	}
	observation := struct {
		Timer               automationTimerObservation `json:"timer"`
		Note                string                     `json:"note"`
		NotificationWarning string                     `json:"notification_warning,omitempty"`
	}{
		Timer:               automationTimerObservation{ID: timer.ID, Message: timer.Message, FireAt: timer.FireAt, RemainingSec: remaining, Repeat: timer.Repeat, TimeOfDay: timer.TimeOfDay},
		Note:                "Timer scheduled. It only sends a reminder toast and desktop notification; it never runs commands or replays actions.",
		NotificationWarning: timerNotificationWarning(executor.service),
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func timerNotificationWarning(service *Service) string {
	if service == nil {
		return ""
	}
	permission, err := service.NotificationPermission()
	if err != nil {
		return "Could not check system notification permission. The timer was created, but reminders may only appear while Qterm is open."
	}
	if !permission.Available || permission.Authorized {
		return ""
	}
	return "System notifications are not authorized. The timer was created, but reminders will only appear inside Qterm. " +
		"Ask the user to enable notifications for Qterm in the system settings."
}

func (executor sessionAgentExecutor) listAutomationTimers(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	timers, err := executor.service.listAITimers(ctx)
	if err != nil {
		return ai.StepResult{}, err
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	if query != "" {
		filtered := make([]model.AITimer, 0, len(timers))
		for _, timer := range timers {
			if strings.Contains(strings.ToLower(timer.ID), query) || strings.Contains(strings.ToLower(timer.Message), query) {
				filtered = append(filtered, timer)
			}
		}
		timers = filtered
	}
	observation := automationTimersObservation{Timers: make([]automationTimerObservation, 0, len(timers)), Total: len(timers)}
	now := time.Now()
	for _, timer := range timers {
		remaining := int(timer.FireAt.Sub(now).Seconds())
		if remaining < 0 {
			remaining = 0
		}
		observation.Timers = append(observation.Timers, automationTimerObservation{
			ID: timer.ID, Message: timer.Message, FireAt: timer.FireAt, RemainingSec: remaining,
		})
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) cancelAutomationTimer(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	id := strings.TrimSpace(args.ID)
	if err := executor.service.cancelAITimer(ctx, id); err != nil {
		return ai.StepResult{}, err
	}
	encoded, err := json.Marshal(struct {
		Cancelled string `json:"cancelled"`
	}{Cancelled: id})
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) watchAutomationTerminal(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		Pattern    string `json:"pattern"`
		Label      string `json:"label"`
		Continuous bool   `json:"continuous"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	sessionID := strings.TrimSpace(request.SessionID)
	if sessionID == "" {
		return ai.StepResult{}, errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "session_id: terminal watches require a session")
	}
	watch, err := executor.service.createAITerminalWatch(ctx, model.AITerminalWatchInput{
		SessionID: sessionID, Pattern: args.Pattern, Label: args.Label, Continuous: args.Continuous,
	})
	if err != nil {
		return ai.StepResult{}, err
	}
	note := "Terminal output watch started. It is one-shot; it matches up to the latest 8 KiB and when it matches, the user is notified and the watch is removed. Matched output is never returned to you."
	if watch.Continuous {
		note = "Terminal output watch started. It stays active and notifies the user once per new output chunk whenever it matches (up to the latest 8 KiB lookback for patterns spanning chunks). Matched output is never returned to you. Cancel it with cancel_terminal_watch when it is no longer needed."
	}
	observation := struct {
		Watch automationWatchObservation `json:"watch"`
		Note  string                     `json:"note"`
	}{
		Watch: automationWatchObservation{
			ID: watch.ID, SessionID: watch.SessionID, HostID: watch.HostID, HostName: watch.HostName,
			HostAddress: watch.HostAddress, Pattern: watch.Pattern, Label: watch.Label, Continuous: watch.Continuous,
			CreatedAt: watch.CreatedAt,
		},
		Note: note,
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) listAutomationWatches(request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	watches := executor.service.listAITerminalWatches()
	query := strings.ToLower(strings.TrimSpace(args.Query))
	if query != "" {
		filtered := make([]model.AITerminalWatch, 0, len(watches))
		for _, watch := range watches {
			if strings.Contains(strings.ToLower(watch.ID), query) ||
				strings.Contains(strings.ToLower(watch.SessionID), query) ||
				strings.Contains(strings.ToLower(watch.HostID), query) ||
				strings.Contains(strings.ToLower(watch.HostName), query) ||
				strings.Contains(strings.ToLower(watch.HostAddress), query) ||
				strings.Contains(strings.ToLower(watch.Pattern), query) ||
				strings.Contains(strings.ToLower(watch.Label), query) {
				filtered = append(filtered, watch)
			}
		}
		watches = filtered
	}
	observation := automationWatchesObservation{Watches: make([]automationWatchObservation, 0, len(watches)), Total: len(watches)}
	for _, watch := range watches {
		observation.Watches = append(observation.Watches, automationWatchObservation{
			ID: watch.ID, SessionID: watch.SessionID, HostID: watch.HostID, HostName: watch.HostName,
			HostAddress: watch.HostAddress, Pattern: watch.Pattern, Label: watch.Label, Continuous: watch.Continuous,
			CreatedAt: watch.CreatedAt,
		})
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) cancelAutomationWatch(request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	id := strings.TrimSpace(args.ID)
	if err := executor.service.cancelAITerminalWatch(id); err != nil {
		return ai.StepResult{}, err
	}
	encoded, err := json.Marshal(struct {
		Cancelled string `json:"cancelled"`
	}{Cancelled: id})
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}
