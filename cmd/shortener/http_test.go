package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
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

func TestShutdownWaitsForHandlerAndAudit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan audit.Event, 1)
	publisher := audit.NewPublisher(zerolog.Nop(), shutdownObserver{events})
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		if r.Context().Err() != nil {
			t.Error("контекст запроса отменён")
		}
		publisher.Publish(r.Context(), audit.Event{Action: "follow"})
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	clientDone := make(chan error, 1)
	go func() {
		resp, err := server.Client().Get(server.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		clientDone <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	started := make(chan struct{})
	server.Config.RegisterOnShutdown(func() { close(started) })
	done := make(chan error, 1)
	go func() { done <- server.Config.Shutdown(context.Background()) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case err := <-done:
		t.Fatalf("остановка до завершения запроса: %v", err)
	default:
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-clientDone; err != nil {
		t.Fatal(err)
	}
	if err := publisher.Close(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	default:
		t.Fatal("событие потеряно")
	}
}
