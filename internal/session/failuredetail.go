package session

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"changeme/internal/errno"
	"changeme/internal/tunnel"
)

type connectionFailure struct {
	messageKey string
	detail     string
}

const failureDetailLimit = 300

var urlCredentialsPattern = regexp.MustCompile(`//[^/@\s]+@`)

var secretAssignmentPattern = regexp.MustCompile(
	`(?i)\b(password|passwd|passphrase|secret|token|privatekey|private_key)=([^\s,&;]+)`,
)

func describeFailureCause(err error) string {
	if err == nil {
		return ""
	}
	var candidate error
	for current := err; current != nil; current = errors.Unwrap(current) {
		var connectErr *tunnel.ConnectError
		if errors.As(current, &connectErr) && connectErr == current {
			continue
		}
		if errno.Extract(current) == current {
			continue
		}
		candidate = current
		break
	}
	if candidate == nil {
		return ""
	}
	return sanitizeFailureDetail(candidate.Error())
}

func sanitizeFailureDetail(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}

	if index := strings.IndexAny(text, "\r\n"); index >= 0 {
		text = strings.TrimSpace(text[:index])
	}
	text = urlCredentialsPattern.ReplaceAllString(text, "//")
	text = secretAssignmentPattern.ReplaceAllString(text, "$1=***")
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > failureDetailLimit {
		runes := []rune(text)
		text = strings.TrimSuffix(string(runes[:failureDetailLimit]), " ") + "…"
	}
	return text
}
