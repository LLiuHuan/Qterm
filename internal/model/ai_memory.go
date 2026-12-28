package model

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalidAIMemory = errors.New("invalid ai memory")

func memoryValidationError(field, reason string) error {
	return &ValidationError{Field: field, Reason: reason, Err: ErrInvalidAIMemory}
}

const (
	MaxAIMemories = 100

	MaxAIMemoryTextRunes = 500

	MaxAIMemoryHostIDLength = 128
)

type AIMemory struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	HostID string `json:"hostId,omitempty"`
}

func NormalizeAIMemory(input AIMemory) (AIMemory, error) {
	id := strings.TrimSpace(input.ID)
	if len(id) > 80 {
		return AIMemory{}, memoryValidationError("id", "ID 过长")
	}
	for _, r := range id {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return AIMemory{}, memoryValidationError("id", "ID 不合法")
		}
	}
	text := strings.Join(strings.Fields(strings.TrimSpace(input.Text)), " ")
	if text == "" {
		return AIMemory{}, memoryValidationError("text", "内容不能为空")
	}
	if !utf8.ValidString(text) {
		return AIMemory{}, memoryValidationError("text", "内容必须是合法的 UTF-8")
	}
	if utf8.RuneCountInString(text) > MaxAIMemoryTextRunes {
		return AIMemory{}, memoryValidationError("text", "内容过长（最多 500 个字符）")
	}
	hostID := strings.TrimSpace(input.HostID)
	if len(hostID) > MaxAIMemoryHostIDLength {
		return AIMemory{}, memoryValidationError("hostId", "主机 ID 过长")
	}
	for _, r := range hostID {
		if unicode.IsControl(r) {
			return AIMemory{}, memoryValidationError("hostId", "主机 ID 不合法")
		}
	}
	return AIMemory{ID: id, Text: text, HostID: hostID}, nil
}
