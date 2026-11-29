package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mikkims/ya/internal/audit"
	"github.com/mikkims/ya/internal/service"
	"github.com/mikkims/ya/internal/storage"
	"github.com/rs/zerolog"
)

type auditRecorder struct{ events chan audit.Event }

func (*auditRecorder) Name() string { return "test" }
func (r *auditRecorder) Observe(_ context.Context, e audit.Event) error {
	r.events <- e
	return nil
}
func TestAuditRoutes(t *testing.T) {
	rec := &auditRecorder{events: make(chan audit.Event, 4)}
	publisher := audit.NewPublisher(zerolog.Nop(), rec)
	router := NewRouterWithAudit([]byte("0123456789abcdef0123456789abcdef"), "http://localhost", service.NewShortener(storage.NewMemory()), nil, publisher)
	start := time.Now().Unix()
	req := httptest.NewRequest("POST", "/", strings.NewReader("https://example.test/path"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatalf("status %d", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	id := strings.TrimPrefix(w.Body.String(), "http://localhost/")
	req = httptest.NewRequest("GET", "/"+id, nil)
	req.AddCookie(cookie)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 307 {
		t.Fatalf("status %d", w.Code)
	}
	req = httptest.NewRequest("POST", "/api/shorten", strings.NewReader(`{"url":"https://other.test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatalf("status %d", w.Code)
	}
	req = httptest.NewRequest("POST", "/", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatal("unexpected error status")
	}
	if err := publisher.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rec.events) != 3 {
		t.Fatalf("events %d", len(rec.events))
	}
	events := []audit.Event{<-rec.events, <-rec.events, <-rec.events}
	for i, e := range events {
		if e.Timestamp < start || e.Timestamp > time.Now().Unix() || e.UserID == "" || e.UserID != events[0].UserID {
			t.Fatalf("invalid event %d: %+v", i, e)
		}
		b, _ := json.Marshal(e)
		var fields map[string]any
		_ = json.Unmarshal(b, &fields)
		if len(fields) != 4 {
			t.Fatal("incorrect event fields")
		}
	}
	if events[0].Action != "shorten" || events[0].URL != "https://example.test/path" || events[1].Action != "follow" || events[1].URL != events[0].URL || events[2].URL != "https://other.test" {
		t.Fatal("incorrect events")
	}
}

type blockedAudit struct {
	started chan struct{}
	release chan struct{}
}

func (*blockedAudit) Name() string { return "test" }
func (a *blockedAudit) Observe(ctx context.Context, _ audit.Event) error {
	select {
	case a.started <- struct{}{}:
	default:
	}
	select {
	case <-a.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func TestAuditDoesNotBlockRoutes(t *testing.T) {
	receiver := &blockedAudit{started: make(chan struct{}, 1), release: make(chan struct{})}
	p := audit.NewPublisher(zerolog.Nop(), receiver)
	defer func() { close(receiver.release); _ = p.Close(context.Background()) }()
	router := NewRouterWithAudit([]byte("0123456789abcdef0123456789abcdef"), "http://localhost", service.NewShortener(storage.NewMemory()), nil, p)
	send := func(req *http.Request) *httptest.ResponseRecorder {
		t.Helper()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { w := httptest.NewRecorder(); router.ServeHTTP(w, req); done <- w }()
		select {
		case w := <-done:
			return w
		case <-time.After(time.Second):
			t.Fatal("audit blocked route")
			return nil
		}
	}
	first := send(httptest.NewRequest("POST", "/", strings.NewReader("https://example.test")))
	if first.Code != 201 {
		t.Fatal(first.Code)
	}
	select {
	case <-receiver.started:
	case <-time.After(time.Second):
		t.Fatal("audit not started")
	}
	cookie := first.Result().Cookies()[0]
	req := httptest.NewRequest("GET", "/"+strings.TrimPrefix(first.Body.String(), "http://localhost/"), nil)
	req.AddCookie(cookie)
	if w := send(req); w.Code != 307 {
		t.Fatal(w.Code)
	}
	req = httptest.NewRequest("POST", "/api/shorten", strings.NewReader(`{"url":"https://second.test"}`))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	if w := send(req); w.Code != 201 {
		t.Fatal(w.Code)
	}
}
