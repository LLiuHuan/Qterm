package model

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalidAIAutomation = errors.New("invalid ai automation")

func automationValidationError(field, reason string) error {
	return &ValidationError{Field: field, Reason: reason, Err: ErrInvalidAIAutomation}
}

const (
	MaxAITimers = 50

	MaxAITimerMessageRunes = 500

	MaxAITimerAfterSeconds = 7 * 24 * 60 * 60

	MaxAITimerSnoozeMinutes = 24 * 60

	MaxAITerminalWatches = 20

	MaxAITerminalWatchPatternBytes = 512

	MaxAITerminalWatchLabelRunes = 120

	MaxAITerminalWatchSessionID = 128
)

type AITimer struct {
	ID      string    `json:"id"`
	Message string    `json:"message"`
	FireAt  time.Time `json:"fireAt"`

	Repeat string `json:"repeat,omitempty"`

	TimeOfDay string `json:"timeOfDay,omitempty"`
}

const (
	AITimerRepeatDaily    = "daily"
	AITimerRepeatWeekdays = "weekdays"
)

type AITimerInput struct {
	AfterSeconds int    `json:"afterSeconds"`
	Message      string `json:"message"`
	Repeat       string `json:"repeat,omitempty"`
}

type AITerminalWatch struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"sessionId"`
	Pattern     string    `json:"pattern"`
	Label       string    `json:"label,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	HostID      string    `json:"hostId,omitempty"`
	HostName    string    `json:"hostName,omitempty"`
	HostAddress string    `json:"hostAddress,omitempty"`
	Continuous  bool      `json:"continuous,omitempty"`
}

type AITerminalWatchInput struct {
	SessionID  string `json:"sessionId"`
	Pattern    string `json:"pattern"`
	Label      string `json:"label,omitempty"`
	Continuous bool   `json:"continuous,omitempty"`
}

type AITerminalWatchHit struct {
	Watch AITerminalWatch `json:"watch"`
	At    time.Time       `json:"at"`
}

type AIAutomationDue struct {
	Timers  []AITimer            `json:"timers,omitempty"`
	Watches []AITerminalWatchHit `json:"watches,omitempty"`
}

type AIAutomationSnapshot struct {
	Timers  []AITimer         `json:"timers"`
	Watches []AITerminalWatch `json:"watches"`
}

func NormalizeAITimerInput(input AITimerInput) (AITimerInput, error) {
	if input.AfterSeconds < 1 || input.AfterSeconds > MaxAITimerAfterSeconds {
		return AITimerInput{}, automationValidationError("afterSeconds", "延迟必须在 1 到 86400 秒之间")
	}
	message := strings.Join(strings.Fields(strings.TrimSpace(input.Message)), " ")
	if message == "" {
		return AITimerInput{}, automationValidationError("message", "提醒文案不能为空")
	}
	if !utf8.ValidString(message) {
		return AITimerInput{}, automationValidationError("message", "提醒文案必须是合法的 UTF-8")
	}
	if utf8.RuneCountInString(message) > MaxAITimerMessageRunes {
		return AITimerInput{}, automationValidationError("message", "提醒文案过长（最多 500 个字符）")
	}
	repeat := strings.ToLower(strings.TrimSpace(input.Repeat))
	if repeat != "" && repeat != AITimerRepeatDaily && repeat != AITimerRepeatWeekdays {
		return AITimerInput{}, automationValidationError("repeat", "重复规则只能是 daily 或 weekdays")
	}
	return AITimerInput{AfterSeconds: input.AfterSeconds, Message: message, Repeat: repeat}, nil
}

func NormalizeAITerminalWatchInput(input AITerminalWatchInput) (AITerminalWatchInput, error) {
	sessionID := strings.TrimSpace(input.SessionID)
	if sessionID == "" {
		return AITerminalWatchInput{}, automationValidationError("sessionId", "会话 ID 不能为空")
	}
	if len(sessionID) > MaxAITerminalWatchSessionID {
		return AITerminalWatchInput{}, automationValidationError("sessionId", "会话 ID 过长")
	}
	if !utf8.ValidString(sessionID) {
		return AITerminalWatchInput{}, automationValidationError("sessionId", "会话 ID 必须是合法的 UTF-8")
	}
	pattern := strings.TrimSpace(input.Pattern)
	if pattern == "" {
		return AITerminalWatchInput{}, automationValidationError("pattern", "匹配模式不能为空")
	}
	if len(pattern) > MaxAITerminalWatchPatternBytes {
		return AITerminalWatchInput{}, automationValidationError("pattern", "匹配模式过长（最多 512 字节）")
	}
	if !utf8.ValidString(pattern) || strings.ContainsRune(pattern, '\x00') {
		return AITerminalWatchInput{}, automationValidationError("pattern", "匹配模式必须是合法的 UTF-8 且不能包含 NUL")
	}
	label := strings.Join(strings.Fields(strings.TrimSpace(input.Label)), " ")
	if !utf8.ValidString(label) {
		return AITerminalWatchInput{}, automationValidationError("label", "监视说明必须是合法的 UTF-8")
	}
	if utf8.RuneCountInString(label) > MaxAITerminalWatchLabelRunes {
		return AITerminalWatchInput{}, automationValidationError("label", "监视说明过长（最多 120 个字符）")
	}
	return AITerminalWatchInput{
		SessionID: sessionID, Pattern: pattern, Label: label, Continuous: input.Continuous,
	}, nil
}
