package ai

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"changeme/internal/model"
)

const (
	maxAgentTimerAfterSeconds = 7 * 24 * 60 * 60
	maxAgentTimerMessageRunes = 500
	maxAgentWatchPatternBytes = 512
	maxAgentWatchLabelRunes   = 120
)

var aiAutomationToolDefs = []ToolDef{
	{
		Name: ToolScheduleTimer,
		Description: "Create a reminder for the user after a delay. It only shows a reminder and desktop notification; " +
			"it never runs a command or replays any action. Use after_seconds (1-604800) and a short user-facing message. " +
			"Optional repeat='daily' or 'weekdays' repeats at the same local time after the user dismisses each reminder. " +
			"The reminder survives an app restart and shows up next time Qterm is running. " +
			"If the observation contains notification_warning, the timer was created but system notifications are unavailable; " +
			"tell the user immediately how to enable notifications and that reminders will still appear inside Qterm.",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"after_seconds": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     maxAgentTimerAfterSeconds,
					"description": "Delay before the reminder fires, in seconds (1-86400).",
				},
				"message": map[string]any{
					"type":        "string",
					"description": "The reminder text shown to the user, in the user's language.",
				},
				"repeat": map[string]any{
					"type":        "string",
					"enum":        []string{"daily", "weekdays"},
					"description": "Optional repeat rule: daily or weekdays at the same local time. Omit for a one-off reminder.",
				},
			},
			"required": []string{"after_seconds", "message"},
		},
		Kind:            StepKindScheduleTimer,
		SideEffect:      SideEffectReadOnly,
		FlatFields:      []string{"after_seconds", "message", "repeat"},
		FallbackExample: `{"action":"schedule_timer","arguments":{"after_seconds":300,"message":"回来检查部署日志","repeat":"daily"}}`,
		Parse:           parseScheduleTimerTool,
	},
	{
		Name:        ToolListTimers,
		Description: "List the pending one-off reminders created for the user, with their id, fire time and message.",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Optional case-insensitive text filter over timer id and message.",
				},
			},
			"required": []string{},
		},
		Kind:            StepKindListTimers,
		SideEffect:      SideEffectReadOnly,
		FlatFields:      []string{"query"},
		FallbackExample: `{"action":"list_timers","arguments":{}}`,
		Parse:           parseListTimersTool,
	},
	{
		Name:        ToolCancelTimer,
		Description: "Cancel one pending reminder. Pass the id returned by list_timers.",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The timer id returned by schedule_timer or list_timers.",
				},
			},
			"required": []string{"id"},
		},
		Kind:            StepKindCancelTimer,
		SideEffect:      SideEffectReadOnly,
		FlatFields:      []string{"id"},
		FallbackExample: `{"action":"cancel_timer","arguments":{"id":"aitimer-0123456789abcdef"}}`,
		Parse:           parseCancelTimerTool,
	},
	{
		Name: ToolWatchTerminal,
		Description: "Watch this session's live terminal output for a regular expression and notify the user when it matches. " +
			"By default the watch is one-shot and removed after the first match; set continuous=true to keep it active and notify on every new match. " +
			"It checks up to the last 8 KiB (so patterns can span chunks) and returns only a watch id. " +
			"It does not return the matched text or reveal terminal output; the user only gets a notification with the label. " +
			"Use pattern and an optional short label (e.g. 'waiting for deploy to finish').",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"pattern": map[string]any{
					"type":        "string",
					"description": "Go/RE2 regular expression matched against new terminal output.",
				},
				"label": map[string]any{
					"type":        "string",
					"description": "Short user-facing note shown when the pattern matches.",
				},
				"continuous": map[string]any{
					"type":        "boolean",
					"description": "Keep watching after a match and notify again on later matches. Defaults to false (one-shot).",
				},
			},
			"required": []string{"pattern"},
		},
		Kind:            StepKindWatchTerminalOutput,
		SideEffect:      SideEffectReadOnly,
		FlatFields:      []string{"pattern", "label", "continuous"},
		FallbackExample: `{"action":"watch_terminal_output","arguments":{"pattern":"(?i)deploy (succeeded|failed)","label":"部署结果"}}`,
		Parse:           parseWatchTerminalTool,
	},
	{
		Name:        ToolListWatches,
		Description: "List the active terminal output watches, with their id, host, pattern, label and whether each is continuous.",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Optional case-insensitive text filter over watch id, session, pattern and label.",
				},
			},
			"required": []string{},
		},
		Kind:            StepKindListTerminalWatches,
		SideEffect:      SideEffectReadOnly,
		FlatFields:      []string{"query"},
		FallbackExample: `{"action":"list_terminal_watches","arguments":{}}`,
		Parse:           parseListWatchesTool,
	},
	{
		Name:        ToolCancelWatch,
		Description: "Cancel one active terminal output watch. Pass the id returned by watch_terminal_output or list_terminal_watches.",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The watch id returned by watch_terminal_output or list_terminal_watches.",
				},
			},
			"required": []string{"id"},
		},
		Kind:            StepKindCancelTerminalWatch,
		SideEffect:      SideEffectReadOnly,
		FlatFields:      []string{"id"},
		FallbackExample: `{"action":"cancel_terminal_watch","arguments":{"id":"aiwatch-0123456789abcdef"}}`,
		Parse:           parseCancelWatchTool,
	},
}

func parseScheduleTimerTool(call ToolCall) (AgentAction, error) {
	arguments := toolArguments(call)
	preview := toolArgumentPreview(arguments)
	var payload struct {
		AfterSeconds int    `json:"after_seconds"`
		Message      string `json:"message"`
		Repeat       string `json:"repeat"`
	}
	if err := decodeStrict(arguments, &payload); err != nil {
		return AgentAction{}, agentInvalidAction("schedule_timer arguments are invalid: " + preview)
	}
	if strings.TrimSpace(payload.Message) == "" {
		return AgentAction{}, agentInvalidAction("schedule_timer message is required")
	}
	if payload.AfterSeconds < 1 || payload.AfterSeconds > maxAgentTimerAfterSeconds {
		return AgentAction{}, agentInvalidAction("schedule_timer after_seconds must be between 1 and 604800")
	}
	repeat := strings.ToLower(strings.TrimSpace(payload.Repeat))
	if repeat != "" && repeat != model.AITimerRepeatDaily && repeat != model.AITimerRepeatWeekdays {
		return AgentAction{}, agentInvalidAction("schedule_timer repeat must be daily or weekdays")
	}
	message := strings.Join(strings.Fields(payload.Message), " ")
	if !utf8.ValidString(message) || utf8.RuneCountInString(message) > maxAgentTimerMessageRunes {
		return AgentAction{}, agentInvalidAction("schedule_timer message is too long")
	}
	normalized, err := json.Marshal(struct {
		AfterSeconds int    `json:"after_seconds"`
		Message      string `json:"message"`
		Repeat       string `json:"repeat,omitempty"`
	}{AfterSeconds: payload.AfterSeconds, Message: message, Repeat: repeat})
	if err != nil {
		return AgentAction{}, agentInvalidAction("schedule_timer arguments are invalid: " + preview)
	}
	return AgentAction{Kind: StepKindScheduleTimer, CallID: strings.TrimSpace(call.ID), Args: normalized}, nil
}

func parseListTimersTool(call ToolCall) (AgentAction, error) {
	var payload struct {
		Query string `json:"query"`
	}
	if err := decodeStrict(toolArguments(call), &payload); err != nil {
		return AgentAction{}, agentInvalidAction("list_timers arguments are invalid")
	}
	normalized, err := json.Marshal(struct {
		Query string `json:"query,omitempty"`
	}{Query: strings.Join(strings.Fields(payload.Query), " ")})
	if err != nil {
		return AgentAction{}, agentInvalidAction("list_timers arguments are invalid")
	}
	return AgentAction{Kind: StepKindListTimers, CallID: strings.TrimSpace(call.ID), Args: normalized}, nil
}

func parseListWatchesTool(call ToolCall) (AgentAction, error) {
	var payload struct {
		Query string `json:"query"`
	}
	if err := decodeStrict(toolArguments(call), &payload); err != nil {
		return AgentAction{}, agentInvalidAction("list_terminal_watches arguments are invalid")
	}
	normalized, err := json.Marshal(struct {
		Query string `json:"query,omitempty"`
	}{Query: strings.Join(strings.Fields(payload.Query), " ")})
	if err != nil {
		return AgentAction{}, agentInvalidAction("list_terminal_watches arguments are invalid")
	}
	return AgentAction{Kind: StepKindListTerminalWatches, CallID: strings.TrimSpace(call.ID), Args: normalized}, nil
}

func parseCancelTimerTool(call ToolCall) (AgentAction, error) {
	return parseAutomationCancelTool(call, "cancel_timer", StepKindCancelTimer)
}

func parseCancelWatchTool(call ToolCall) (AgentAction, error) {
	return parseAutomationCancelTool(call, "cancel_terminal_watch", StepKindCancelTerminalWatch)
}

func parseAutomationCancelTool(call ToolCall, name string, kind StepKind) (AgentAction, error) {
	var payload struct {
		ID string `json:"id"`
	}
	if err := decodeStrict(toolArguments(call), &payload); err != nil {
		return AgentAction{}, agentInvalidAction(name + " arguments are invalid")
	}
	id := strings.TrimSpace(payload.ID)
	if id == "" || len(id) > 80 {
		return AgentAction{}, agentInvalidAction(name + " id is required")
	}
	for _, r := range id {
		if r <= ' ' || r == 0x7f {
			return AgentAction{}, agentInvalidAction(name + " id is invalid")
		}
	}
	normalized, err := json.Marshal(struct {
		ID string `json:"id"`
	}{ID: id})
	if err != nil {
		return AgentAction{}, agentInvalidAction(name + " arguments are invalid")
	}
	return AgentAction{Kind: kind, CallID: strings.TrimSpace(call.ID), Args: normalized}, nil
}

func parseWatchTerminalTool(call ToolCall) (AgentAction, error) {
	arguments := toolArguments(call)
	preview := toolArgumentPreview(arguments)
	var payload struct {
		Pattern    string `json:"pattern"`
		Label      string `json:"label"`
		Continuous bool   `json:"continuous"`
	}
	if err := decodeStrict(arguments, &payload); err != nil {
		return AgentAction{}, agentInvalidAction("watch_terminal_output arguments are invalid: " + preview)
	}
	pattern := strings.TrimSpace(payload.Pattern)
	if pattern == "" || len(pattern) > maxAgentWatchPatternBytes || !utf8.ValidString(pattern) || strings.ContainsRune(pattern, '\x00') {
		return AgentAction{}, agentInvalidAction("watch_terminal_output pattern is invalid")
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return AgentAction{}, agentInvalidAction("watch_terminal_output pattern is not a valid regular expression")
	}
	label := strings.Join(strings.Fields(payload.Label), " ")
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) > maxAgentWatchLabelRunes {
		return AgentAction{}, agentInvalidAction("watch_terminal_output label is too long")
	}
	normalized, err := json.Marshal(struct {
		Pattern    string `json:"pattern"`
		Label      string `json:"label,omitempty"`
		Continuous bool   `json:"continuous,omitempty"`
	}{Pattern: pattern, Label: label, Continuous: payload.Continuous})
	if err != nil {
		return AgentAction{}, agentInvalidAction("watch_terminal_output arguments are invalid: " + preview)
	}
	return AgentAction{Kind: StepKindWatchTerminalOutput, CallID: strings.TrimSpace(call.ID), Args: normalized}, nil
}
