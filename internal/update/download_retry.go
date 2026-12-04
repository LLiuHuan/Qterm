package update

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

const (
	downloadAttempts = 3

	downloadRetryBase = 2 * time.Second
)

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Service) doDownloadAttempt(ctx context.Context, url string) (*http.Response, error) {
	build := func() (*http.Request, error) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("User-Agent", "Qterm-Updater")
		return request, nil
	}
	sleep := s.sleepDownload
	if sleep == nil {
		sleep = sleepContext
	}
	var lastErr error
	for attempt := 1; attempt <= downloadAttempts; attempt++ {
		request, err := build()
		if err != nil {
			return nil, err
		}
		response, err := s.downloadClient.Do(request)
		if err == nil {
			return response, nil
		}
		lastErr = err

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt == downloadAttempts {
			break
		}
		slog.Warn("update download attempt failed, retrying",
			"event", "update.download.retrying",
			"attempt", attempt,
			"total", downloadAttempts,
			"error", err,
		)
		if err := sleep(ctx, time.Duration(attempt)*downloadRetryBase); err != nil {
			return nil, err
		}
	}
	return nil, lastErr
}
