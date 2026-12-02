package audit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

type closeErrorBody struct {
	io.Reader
	closes *int
}

func (b closeErrorBody) Close() error { *b.closes++; return errors.New("close failed") }

type responseTransport struct{ status, calls, closes int }

func (r *responseTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	return &http.Response{StatusCode: r.status, Body: closeErrorBody{Reader: bytes.NewReader(nil), closes: &r.closes}, Header: make(http.Header)}, nil
}

func TestHTTPCloseError(t *testing.T) {
	for _, status := range []int{200, 201, 204, 299} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			h, err := NewHTTP("http://example.test")
			if err != nil {
				t.Fatal(err)
			}
			transport := &responseTransport{status: status}
			h.client.Transport = transport
			if err := h.Observe(context.Background(), Event{}); err != nil {
				t.Fatal(err)
			}
			if transport.calls != 1 || transport.closes != 1 {
				t.Fatalf("calls=%d closes=%d", transport.calls, transport.closes)
			}
		})
	}
}

type testObserver struct {
	events []Event
	fail   bool
}

func (o *testObserver) Name() string { return "test" }
func (o *testObserver) Observe(_ context.Context, e Event) error {
	o.events = append(o.events, e)
	if o.fail {
		return errors.New("secret")
	}
	return nil
}
func TestPublisherContinues(t *testing.T) {
	a, b := &testObserver{fail: true}, &testObserver{}
	e := Event{Timestamp: 42, Action: "shorten", UserID: "user", URL: "https://example.test"}
	p := NewPublisher(zerolog.Nop(), a, b)
	p.Publish(context.Background(), e)
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.events) != 1 || len(b.events) != 1 || b.events[0] != e {
		t.Fatal("event was not delivered to both observers")
	}
}
func TestFileAppendConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit")
	if err := os.WriteFile(path, []byte("existing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := NewFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.Observe(context.Background(), Event{URL: "line\nbreak"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := data.Close(); err != nil {
			t.Errorf("close audit file: %v", err)
		}
	}()
	s := bufio.NewScanner(data)
	if !s.Scan() || s.Text() != "existing" {
		t.Fatal("existing content lost")
	}
	count := 0
	for s.Scan() {
		var e Event
		if err := json.Unmarshal(s.Bytes(), &e); err != nil || e.URL != "line\nbreak" {
			t.Fatal("invalid JSON line", err)
		}
		count++
	}
	if s.Err() != nil || count != 50 {
		t.Fatalf("lines: %d, error: %v", count, s.Err())
	}
}
func TestHTTP(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incorrect request")
		}
		var event Event
		if json.NewDecoder(r.Body).Decode(&event) != nil || event.URL != "https://example.test" {
			t.Error("incorrect body")
		}
		w.Header().Set("Location", "/other")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	h, err := NewHTTP(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if h.Observe(context.Background(), Event{URL: "https://example.test"}) == nil || calls != 1 {
		t.Fatal("redirect should fail without retry")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if h.Observe(ctx, Event{}) == nil {
		t.Fatal("cancelled request succeeded")
	}
	for _, u := range []string{"relative", "ftp://example.test", "http://"} {
		if _, err := NewHTTP(u); err == nil {
			t.Errorf("accepted %q", u)
		}
	}
}

type gatedObserver struct {
	name    string
	started chan struct{}
	release chan struct{}
	events  chan Event
}

func (o *gatedObserver) Name() string { return o.name }
func (o *gatedObserver) Observe(ctx context.Context, e Event) error {
	if o.started != nil {
		select {
		case o.started <- struct{}{}:
		default:
		}
	}
	if o.release != nil {
		select {
		case <-o.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	o.events <- e
	return nil
}

func TestPublisherIsolationOverflowAndClose(t *testing.T) {
	slow := &gatedObserver{name: "slow", started: make(chan struct{}, 1), release: make(chan struct{}), events: make(chan Event, 101)}
	fast := &gatedObserver{name: "fast", events: make(chan Event, 102)}
	p := NewPublisher(zerolog.Nop(), slow, fast)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	p.Publish(canceled, Event{Timestamp: 1})
	<-slow.started
	select {
	case e := <-fast.events:
		if e.Timestamp != 1 {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("fast receiver blocked")
	}
	for i := 0; i < 101; i++ {
		p.Publish(context.Background(), Event{Timestamp: int64(i + 2)})
	}
	close(slow.release)
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.Publish(context.Background(), Event{})
	if len(slow.events) != 101 {
		t.Fatalf("got %d events", len(slow.events))
	}
	for i := 0; i < 101; i++ {
		if e := <-slow.events; e.Timestamp != int64(i+1) {
			t.Fatalf("out of order: %d", e.Timestamp)
		}
	}
}

func TestPublisherCancellationAndConcurrentClose(t *testing.T) {
	slow := &gatedObserver{name: "slow", started: make(chan struct{}, 1), release: make(chan struct{}), events: make(chan Event, 1)}
	p := NewPublisher(zerolog.Nop(), slow)
	p.Publish(context.Background(), Event{})
	<-slow.started
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() { defer wg.Done(); p.Publish(context.Background(), Event{}) }()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("close: %v", err)
	}
	wg.Wait()
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	var nilPublisher *Publisher
	nilPublisher.Publish(context.Background(), Event{})
	if err := nilPublisher.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPRetries(t *testing.T) {
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		bodies = append(bodies, body)
		if len(bodies) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	receiver, err := NewHTTP(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Observe(context.Background(), Event{Action: "follow"}); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 3 || !bytes.Equal(bodies[0], bodies[1]) || !bytes.Equal(bodies[1], bodies[2]) {
		t.Fatalf("unexpected attempts: %d", len(bodies))
	}
}

func TestHTTPStatusAndCancellation(t *testing.T) {
	for _, tc := range []struct{ status, calls int }{{400, 1}, {408, 3}, {429, 3}, {500, 3}, {503, 3}, {302, 1}, {600, 1}} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(tc.status) }))
			defer server.Close()
			receiver, err := NewHTTP(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			if err := receiver.Observe(context.Background(), Event{}); err == nil {
				t.Fatal("status accepted")
			}
			if calls != tc.calls {
				t.Fatalf("calls = %d", calls)
			}
		})
	}
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { started <- struct{}{}; w.WriteHeader(503) }))
	defer server.Close()
	receiver, err := NewHTTP(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- receiver.Observe(ctx, Event{}) }()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

type failingTransport struct {
	calls int
	err   error
}

type cancelTransport struct{ started chan struct{} }

func (c cancelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	close(c.started)
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func TestHTTPCancelDuringAttempt(t *testing.T) {
	receiver, err := NewHTTP("http://example.test")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	receiver.client.Transport = cancelTransport{started: started}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- receiver.Observe(ctx, Event{}) }()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func (f *failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls++
	return nil, f.err
}
func TestHTTPTransportErrorIsSafe(t *testing.T) {
	receiver, err := NewHTTP("http://example.test")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("sensitive userinfo and query")
	transport := &failingTransport{err: sentinel}
	receiver.client.Transport = transport
	err = receiver.Observe(context.Background(), Event{})
	if err == nil || strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "example.test") || transport.calls != 3 {
		t.Fatalf("unsafe error or retries: %v, %d", err, transport.calls)
	}
	var urlErr *url.Error
	if !errors.Is(err, sentinel) || !errors.As(err, &urlErr) {
		t.Fatalf("lost transport chain: %v", err)
	}
	var output bytes.Buffer
	p := NewPublisher(zerolog.New(&output), receiver)
	p.Publish(context.Background(), Event{})
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if log := output.String(); strings.Contains(log, "sensitive") || strings.Contains(log, "example.test") || !strings.Contains(log, "audit HTTP transport failure") {
		t.Fatalf("unsafe publisher log: %s", log)
	}
	transport.err = syscall.ECONNREFUSED
	if err := receiver.Observe(context.Background(), Event{}); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("lost transport cause: %v", err)
	}
}
func TestHTTPAttemptTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() { close(release); server.Close() }()
	receiver, err := NewHTTP(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := receiver.Observe(context.Background(), Event{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Fatalf("exceeded delivery budget: %v", elapsed)
	}
}
