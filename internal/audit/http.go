package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

const httpAttemptTimeout = time.Second

// HTTP отправляет события аудита по HTTP.
type HTTP struct {
	url    string
	client *http.Client
}

// NewHTTP создаёт получателя для абсолютного HTTP или HTTPS URL либо возвращает ошибку.
// Доставка ограничена тремя и не следует перенаправлениям.
func NewHTTP(address string) (*HTTP, error) {
	u, err := url.Parse(address)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("invalid audit URL")
	}
	return &HTTP{url: address, client: &http.Client{Timeout: httpAttemptTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Name возвращает имя получателя.
func (*HTTP) Name() string { return "http" }

// Observe отправляет событие методом POST с указанным контекстом и возвращает ошибку при ответе вне 2xx.
func (h *HTTP) Observe(ctx context.Context, event Event) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var result error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * 100 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		attemptCtx, stop := context.WithTimeout(ctx, httpAttemptTimeout)
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, h.url, bytes.NewReader(data))
		if err != nil {
			stop()
			return errors.New("invalid audit request")
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := h.client.Do(req)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				result = context.Canceled
			} else if errors.Is(err, context.DeadlineExceeded) {
				result = context.DeadlineExceeded
			} else if errors.Is(err, syscall.ECONNREFUSED) {
				result = fmt.Errorf("audit HTTP transport: %w", syscall.ECONNREFUSED)
			} else if errors.Is(err, syscall.ECONNRESET) {
				result = fmt.Errorf("audit HTTP transport: %w", syscall.ECONNRESET)
			} else if errors.Is(err, io.EOF) {
				result = fmt.Errorf("audit HTTP transport: %w", io.EOF)
			} else {
				result = errors.New("audit HTTP transport failure")
			}
			stop()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		closeErr := resp.Body.Close()
		stop()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if closeErr != nil {
				return errors.New("audit HTTP response close failed")
			}
			return nil
		}
		result = fmt.Errorf("audit HTTP status %d", resp.StatusCode)
		if resp.StatusCode != 408 && resp.StatusCode != 429 && (resp.StatusCode < 500 || resp.StatusCode >= 600) {
			return result
		}
	}
	return result
}
