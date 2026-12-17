package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mikkims/ya/internal/audit"
	"github.com/rs/zerolog"
)

func TestTLSConfig(t *testing.T) {
	for _, tt := range []struct{ address, host string }{{"example.test:8080", "example.test"}, {"192.0.2.1:8080", "192.0.2.1"}, {"[::]:8080", "::1"}} {
		t.Run(tt.address, func(t *testing.T) {
			before := time.Now()
			cfg, err := newTLSConfig(tt.address)
			if err != nil {
				t.Fatal(err)
			}
			cert, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
			if err != nil {
				t.Fatal(err)
			}
			if cfg.MinVersion != tls.VersionTLS12 || cert.SerialNumber.Sign() <= 0 || len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
				t.Fatal("unexpected TLS certificate properties")
			}
			if cert.Subject.CommonName == "" || cert.Issuer.CommonName == "" || !bytes.Equal(cert.RawSubject, cert.RawIssuer) {
				t.Fatal("certificate subject and issuer must be nonempty and identical")
			}
			if cert.NotBefore.After(before.Add(-4*time.Minute)) || cert.NotBefore.Before(before.Add(-6*time.Minute)) || cert.NotAfter.Before(before.Add(29*24*time.Hour)) || cert.NotAfter.After(time.Now().Add(30*24*time.Hour+time.Minute)) {
				t.Fatal("unexpected validity")
			}
			for _, host := range []string{"localhost", "127.0.0.1", "::1", tt.host} {
				if err := cert.VerifyHostname(host); err != nil {
					t.Fatal(err)
				}
			}
			other, err := newTLSConfig(tt.address)
			if err != nil {
				t.Fatal(err)
			}
			second, err := x509.ParseCertificate(other.Certificates[0].Certificate[0])
			if err != nil {
				t.Fatal(err)
			}
			if string(cert.RawSubjectPublicKeyInfo) == string(second.RawSubjectPublicKeyInfo) {
				t.Fatal("key reused")
			}
		})
	}
}

func TestHTTPSHandshake(t *testing.T) {
	cfg, err := newTLSConfig("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	server.TLS = cfg
	server.StartTLS()
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}, Timeout: 5 * time.Second}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close response body: %v", err)
		}
	}()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

type shutdownObserver struct{ events chan audit.Event }

func (o shutdownObserver) Name() string { return "test" }
func (o shutdownObserver) Observe(_ context.Context, event audit.Event) error {
	o.events <- event
	return nil
}

func TestShutdownHTTPWaitsBeforeAuditClose(t *testing.T) {
	for _, forced := range []bool{false, true} {
		name := "graceful"
		if forced {
			name = "deadline"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			events := make(chan audit.Event, 1)
			publisher := audit.NewPublisher(zerolog.Nop(), shutdownObserver{events})
			defer func() { _ = publisher.Close(ctx) }()
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			event := audit.Event{Action: "follow", URL: "https://example.com/original"}
			tracked, wait := trackRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				if forced {
					<-r.Context().Done()
					close(canceled)
				}
				<-release
				publisher.Publish(r.Context(), event)
				w.WriteHeader(http.StatusNoContent)
			}))
			server := httptest.NewServer(tracked)
			defer server.Close()
			defer unblock()
			clientDone := make(chan error, 1)
			go func() {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
				if err != nil {
					clientDone <- err
					return
				}
				response, err := server.Client().Do(req)
				if err == nil {
					_, _ = io.Copy(io.Discard, response.Body)
					_ = response.Body.Close()
				}
				clientDone <- err
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("handler did not start")
			}
			shutdownStarted := make(chan struct{})
			server.Config.RegisterOnShutdown(func() { close(shutdownStarted) })
			shutdownDone := make(chan error, 1)
			shutdownCtx := ctx
			if forced {
				var expire context.CancelFunc
				shutdownCtx, expire = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer expire()
			}
			go func() { shutdownDone <- shutdownHTTP(shutdownCtx, server.Config, wait) }()
			select {
			case <-shutdownStarted:
			case <-ctx.Done():
				t.Fatal("shutdown did not start")
			}
			if forced {
				select {
				case <-canceled:
				case <-ctx.Done():
					t.Fatal("connection close did not cancel request")
				}
			}
			select {
			case err := <-shutdownDone:
				t.Fatalf("shutdown returned before handler: %v", err)
			default:
			}
			unblock()
			select {
			case err := <-shutdownDone:
				if forced && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("deadline error = %v", err)
				}
				if !forced && err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("shutdown did not finish")
			}
			if err := publisher.Close(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-events:
				if got != event {
					t.Fatalf("event = %#v", got)
				}
			default:
				t.Fatal("late handler event lost")
			}
			select {
			case err := <-clientDone:
				if !forced && err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("client did not finish")
			}
		})
	}
}

func TestTrackRequestsStopsAdmission(t *testing.T) {
	handler, wait := trackRequests(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	var requests sync.WaitGroup
	for range 100 {
		requests.Go(func() { handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil)) })
	}
	wait()
	requests.Wait()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
}
