package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

type stoppingObserver struct{ started, canceled, release, stopped chan struct{} }

func (*stoppingObserver) Name() string { return "test" }
func (o *stoppingObserver) Observe(ctx context.Context, _ Event) error {
	close(o.started)
	<-ctx.Done()
	close(o.canceled)
	<-o.release
	close(o.stopped)
	return ctx.Err()
}
func TestPublisherCloseWaitsForObserver(t *testing.T) {
	o := &stoppingObserver{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}
	p := NewPublisher(zerolog.Nop(), o)
	var once sync.Once
	release := func() { once.Do(func() { close(o.release) }) }
	t.Cleanup(func() { release(); _ = p.Close(context.Background()) })
	p.Publish(context.Background(), Event{})
	select {
	case <-o.started:
	case <-time.After(time.Second):
		t.Fatal("observer not started")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() { done <- p.Close(ctx) }()
	select {
	case <-o.canceled:
	case <-time.After(time.Second):
		t.Fatal("observer not canceled")
	}
	select {
	case <-done:
		t.Fatal("Close returned while observer was still using resources")
	case <-time.After(20 * time.Millisecond):
	}
	release()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not wait for observer")
	}
	select {
	case <-o.stopped:
	default:
		t.Fatal("observer still running")
	}
}
func TestPublisherErrorUsesStructuredLogger(t *testing.T) {
	var output bytes.Buffer
	p := NewPublisher(zerolog.New(&output), &testObserver{fail: true})
	p.Publish(context.Background(), Event{URL: "https://example.test/private?token=not-for-logs"})
	if err := p.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["receiver"] != "test" || entry["err"] != "secret" || entry["level"] != "error" {
		t.Fatalf("missing structured error: %v", entry)
	}
	if strings.Contains(output.String(), "private") || strings.Contains(output.String(), "not-for-logs") {
		t.Fatal("event URL was logged")
	}
}
