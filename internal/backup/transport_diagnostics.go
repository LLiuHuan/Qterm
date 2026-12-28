package backup

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"syscall"
	"unicode"
	"unicode/utf8"
)

type targetDetailError struct {
	err    error
	detail string
}

func (e *targetDetailError) Error() string            { return e.err.Error() }
func (e *targetDetailError) Unwrap() error            { return e.err }
func (e *targetDetailError) safeTargetDetail() string { return e.detail }

func sanitizeTargetDetail(value string) string {
	const maxTargetDetailBytes = 200
	if value == "" || len(value) > maxTargetDetailBytes || !utf8.ValidString(value) {
		return ""
	}
	for _, r := range value {
		if !unicode.IsPrint(r) {
			return ""
		}
	}
	return value
}

func withTargetDetail(err error, detail string) error {
	if err == nil || detail == "" {
		return err
	}
	return &targetDetailError{err: err, detail: detail}
}

type targetTransportError struct {
	cause  error
	detail string
}

func (e *targetTransportError) Error() string {
	if e == nil {
		return ErrTargetTransport.Error()
	}
	if e.detail == "" {
		return ErrTargetTransport.Error()
	}
	return fmt.Sprintf("%v: %s", ErrTargetTransport, e.detail)
}

func (e *targetTransportError) Unwrap() []error {
	if e == nil || e.cause == nil {
		return []error{ErrTargetTransport}
	}
	return []error{ErrTargetTransport, e.cause}
}

func (e *targetTransportError) safeTargetDetail() string {
	if e == nil {
		return ""
	}
	return e.detail
}

func newTargetTransportError(cause error) error {
	if cause == nil {
		return ErrTargetTransport
	}
	var existing *targetTransportError
	if errors.As(cause, &existing) {
		return existing
	}
	detail := transportErrorDetail(cause)
	if detail == "" {
		detail = "network error"
	}
	return &targetTransportError{cause: cause, detail: detail}
}

func transportErrorDetail(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "request timeout"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		if detail := transportErrorDetail(urlErr.Err); detail != "" {
			return detail
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "DNS lookup failed"
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return "TLS certificate verification failed"
	}
	var unknownAuthority x509.UnknownAuthorityError
	if errors.As(err, &unknownAuthority) {
		return "TLS certificate verification failed"
	}
	var hostnameErr x509.HostnameError
	if errors.As(err, &hostnameErr) {
		return "TLS certificate verification failed"
	}
	var recordErr tls.RecordHeaderError
	if errors.As(err, &recordErr) {
		return "TLS handshake failed"
	}
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.Is(err, syscall.ETIMEDOUT):
		return "connection timed out"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "host unreachable"
	case errors.Is(err, syscall.ENETUNREACH):
		return "network unreachable"
	case errors.Is(err, syscall.EPIPE):
		return "broken pipe"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "connection closed"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "request timeout"
		}
		return "network error"
	}
	return ""
}

func targetHTTPStatusDetail(method string, status int) string {
	if method == "" {
		return "HTTP " + strconv.Itoa(status)
	}
	return method + " HTTP " + strconv.Itoa(status)
}

func sanitizeTargetErrorCode(code string) string {
	const maxCodeBytes = 64
	if code == "" || len(code) > maxCodeBytes {
		return ""
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return ""
		}
	}
	return code
}
