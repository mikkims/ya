package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mikkims/ya/internal/audit"
	"github.com/mikkims/ya/internal/service"
	"github.com/mikkims/ya/internal/storage"
	"github.com/rs/zerolog"
)

func TestShutdownProcessHelper(t *testing.T) {
	if os.Getenv("SHORTENER_SHUTDOWN_HELPER") != "1" {
		return
	}
	addr, dir := os.Getenv("TEST_ADDRESS"), os.Getenv("TEST_DIR")
	store, err := storage.NewFile(filepath.Join(dir, "urls.json"), zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SaveBatch(context.Background(), []storage.URL{{ID: "id", OriginalURL: "https://example.test", UserID: "user"}}); err != nil {
		t.Fatal(err)
	}
	s := service.NewShortener(store, service.DeleteOptions{BufferSize: 100, FlushInterval: time.Hour})
	file, err := audit.NewFile(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	publisher := audit.NewPublisher(zerolog.Nop(), file)
	release := os.NewFile(3, "release")
	entered := os.NewFile(4, "entered")
	server := &http.Server{Addr: addr, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if _, err := entered.Write([]byte{1}); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		var b [1]byte
		if _, err := io.ReadFull(release, b[:]); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if err := r.Context().Err(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if err := s.Delete(r.Context(), []string{"id"}, "user"); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		publisher.Publish(r.Context(), audit.Event{Action: "follow", URL: "https://example.test"})
		w.WriteHeader(http.StatusNoContent)
	})}
	https := os.Getenv("TEST_HTTPS") == "1"
	if https {
		server.TLSConfig, err = newTLSConfig(addr)
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)
	defer stop()
	if err := runServer(ctx, server, s, https); err != nil {
		t.Fatal(err)
	}
	if err := publisher.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func reserveAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func waitReady(t *testing.T, client *http.Client, url string, done <-chan error) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		resp, err := client.Get(url + "/ready")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				return
			}
		}
		select {
		case err := <-done:
			t.Fatalf("process stopped before readiness: %v", err)
		case <-deadline:
			t.Fatal("readiness deadline")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestRunServerSignalDrainsActiveRequest(t *testing.T) {
	for _, tc := range []struct {
		name        string
		sig         syscall.Signal
		https, slow bool
	}{{"term", syscall.SIGTERM, false, true}, {"interrupt", syscall.SIGINT, true, false}, {"quit", syscall.SIGQUIT, false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			addr, dir := reserveAddress(t), t.TempDir()
			childRead, parentWrite, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = parentWrite.Close() }()
			parentRead, childWrite, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = parentRead.Close() }()
			cmd := exec.Command(os.Args[0], "-test.run=^TestShutdownProcessHelper$")
			cmd.Env = append(os.Environ(), "SHORTENER_SHUTDOWN_HELPER=1", "TEST_ADDRESS="+addr, "TEST_DIR="+dir, fmt.Sprintf("TEST_HTTPS=%d", boolInt(tc.https)))
			cmd.ExtraFiles = []*os.File{childRead, childWrite}
			log, err := os.Create(filepath.Join(dir, "child.log"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = log.Close() }()
			cmd.Stdout = log
			cmd.Stderr = log
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			_ = childRead.Close()
			_ = childWrite.Close()
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			defer func() { _ = cmd.Process.Kill() }()
			transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} // Test server creates a temporary certificate.
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 25 * time.Second}
			scheme := "http"
			if tc.https {
				scheme = "https"
			}
			url := scheme + "://" + addr
			waitReady(t, client, url, done)
			response := make(chan error, 1)
			go func() {
				r, e := client.Get(url + "/slow")
				if e == nil {
					_ = r.Body.Close()
					if r.StatusCode != http.StatusNoContent {
						e = fmt.Errorf("status %d", r.StatusCode)
					}
				}
				response <- e
			}()
			entered := make(chan error, 1)
			go func() { var b [1]byte; _, e := io.ReadFull(parentRead, b[:]); entered <- e }()
			select {
			case err := <-entered:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("handler did not start")
			}
			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatal(err)
			}
			deadline := time.After(5 * time.Second)
			for {
				c, e := net.DialTimeout("tcp", addr, 100*time.Millisecond)
				if e != nil {
					break
				}
				_ = c.Close()
				select {
				case <-deadline:
					t.Fatal("listener still open")
				case <-time.After(20 * time.Millisecond):
				}
			}
			if tc.slow {
				select {
				case err := <-response:
					t.Fatalf("request ended early: %v", err)
				case <-time.After(11 * time.Second):
				}
			}
			select {
			case err := <-done:
				t.Fatalf("process ended before handler: %v", err)
			default:
			}
			if _, err := parentWrite.Write([]byte{1}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-response:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("request did not finish")
			}
			select {
			case err := <-done:
				if err != nil {
					b, _ := os.ReadFile(filepath.Join(dir, "child.log"))
					t.Fatalf("process: %v: %s", err, b)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("process did not stop")
			}
			restored, err := storage.NewFile(filepath.Join(dir, "urls.json"), zerolog.Nop())
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := restored.Get(context.Background(), "id"); !errors.Is(err, storage.ErrURLDeleted) {
				t.Fatalf("late deletion: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
			if err != nil || !strings.Contains(string(data), "https://example.test") {
				t.Fatalf("audit: %q %v", data, err)
			}
		})
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func TestShortenerBinarySignals(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "shortener")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, output)
	}
	for _, tc := range []struct {
		name  string
		sig   syscall.Signal
		https bool
	}{{"term", syscall.SIGTERM, false}, {"interrupt", syscall.SIGINT, true}, {"quit", syscall.SIGQUIT, false}} {
		t.Run(tc.name, func(t *testing.T) {
			addr, dir := reserveAddress(t), t.TempDir()
			scheme := "http"
			if tc.https {
				scheme = "https"
			}
			base := scheme + "://" + addr
			cmd := exec.Command(binary, "-a", addr, "-b", base, "-f", filepath.Join(dir, "urls.json"), "-audit-file", filepath.Join(dir, "audit.jsonl"), "-delete-flush-interval", "1h", fmt.Sprintf("-s=%t", tc.https))
			cmd.Env = []string{}
			log, err := os.Create(filepath.Join(dir, "child.log"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = log.Close() }()
			cmd.Stdout = log
			cmd.Stderr = log
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			defer func() { _ = cmd.Process.Kill() }()
			transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} // The binary creates a temporary certificate.
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			deadline := time.After(10 * time.Second)
			for {
				resp, e := client.Get(base + "/unknown")
				if e == nil {
					_ = resp.Body.Close()
					break
				}
				select {
				case e := <-done:
					t.Fatalf("startup: %v", e)
				case <-deadline:
					t.Fatal("startup timeout")
				case <-time.After(20 * time.Millisecond):
				}
			}
			resp, err := client.Post(base+"/", "text/plain", strings.NewReader("https://example.test/binary"))
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusCreated {
				t.Fatalf("create: %d %s %v", resp.StatusCode, data, err)
			}
			cookies := resp.Cookies()
			if len(cookies) == 0 {
				t.Fatal("missing cookie")
			}
			parts := strings.Split(strings.TrimSpace(string(data)), "/")
			id := parts[len(parts)-1]
			req, err := http.NewRequest(http.MethodDelete, base+"/api/user/urls", strings.NewReader(fmt.Sprintf("[%q]", id)))
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(cookies[0])
			req.Header.Set("Content-Type", "application/json")
			resp, err = client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusAccepted {
				t.Fatalf("delete status %d", resp.StatusCode)
			}
			var slow net.Conn
			var slowReader *bufio.Reader
			if tc.sig == syscall.SIGTERM {
				slow, err = net.DialTimeout("tcp", addr, 3*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = slow.Close() }()
				_ = slow.SetDeadline(time.Now().Add(25 * time.Second))
				body := "https://example.test/slow"
				_, err = fmt.Fprintf(slow, "POST / HTTP/1.1\r\nHost: %s\r\nContent-Length: %d\r\nExpect: 100-continue\r\nConnection: close\r\n\r\n", addr, len(body))
				if err != nil {
					t.Fatal(err)
				}
				slowReader = bufio.NewReader(slow)
				interim, err := http.ReadResponse(slowReader, nil)
				if err != nil {
					t.Fatal(err)
				}
				_ = interim.Body.Close()
				if interim.StatusCode != http.StatusContinue {
					t.Fatalf("continue: %v", interim.StatusCode)
				}
				if _, err := io.WriteString(slow, body[:5]); err != nil {
					t.Fatal(err)
				}
			}
			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatal(err)
			}
			if slow != nil {
				deadline := time.After(5 * time.Second)
				for {
					c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
					if err != nil {
						break
					}
					_ = c.Close()
					select {
					case <-deadline:
						t.Fatal("listener still open")
					case <-time.After(20 * time.Millisecond):
					}
				}
				select {
				case err := <-done:
					t.Fatalf("process exited during request: %v", err)
				case <-time.After(11 * time.Second):
				}
				if _, err := io.WriteString(slow, "://example.test/slow"); err != nil {
					t.Fatal(err)
				}
				result, err := http.ReadResponse(slowReader, nil)
				if err != nil {
					t.Fatal(err)
				}
				_ = result.Body.Close()
				if result.StatusCode != http.StatusCreated {
					t.Fatalf("slow request status: %d", result.StatusCode)
				}
			}
			select {
			case err := <-done:
				if err != nil {
					b, _ := os.ReadFile(filepath.Join(dir, "child.log"))
					t.Fatalf("process %v: %s", err, b)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("shutdown timeout")
			}
			restored, err := storage.NewFile(filepath.Join(dir, "urls.json"), zerolog.Nop())
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := restored.Get(context.Background(), id); !errors.Is(err, storage.ErrURLDeleted) {
				t.Fatalf("deleted URL: %v", err)
			}
			auditData, err := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
			if err != nil || !strings.Contains(string(auditData), "https://example.test/binary") {
				t.Fatalf("audit: %q %v", auditData, err)
			}
		})
	}
}

type shutdownFailingStorage struct {
	service.URLStorage
	err error
}

func (s shutdownFailingStorage) Delete(context.Context, []string, string) error { return s.err }

func TestRunServerListenerErrorStopsWorker(t *testing.T) {
	s := service.NewShortener(storage.NewMemory())
	done := make(chan error, 1)
	go func() { done <- runServer(context.Background(), &http.Server{Addr: "invalid address"}, s, false) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected listener error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop")
	}
}

func TestRunServerWorkerErrorStopsListener(t *testing.T) {
	want := errors.New("delete failure")
	s := service.NewShortener(shutdownFailingStorage{err: want}, service.DeleteOptions{BufferSize: 1, FlushInterval: time.Hour})
	if err := s.Delete(context.Background(), []string{"id"}, "user"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	addr := reserveAddress(t)
	go func() { done <- runServer(context.Background(), &http.Server{Addr: addr}, s, false) }()
	select {
	case err := <-done:
		if !errors.Is(err, want) {
			t.Fatalf("worker error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestRunServerAlreadyStoppedWorker(t *testing.T) {
	s := service.NewShortener(storage.NewMemory())
	s.CloseDeleteInput()
	if err := s.RunDeleteWorker(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	addr := reserveAddress(t)
	go func() { done <- runServer(context.Background(), &http.Server{Addr: addr}, s, false) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("already stopped worker blocked shutdown")
	}
}

func TestShortenerLogsFinalFlushFailure(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "shortener")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, output)
	}
	addr, dir := reserveAddress(t), t.TempDir()
	storeDir := filepath.Join(dir, "storage")
	base := "http://" + addr
	cmd := exec.Command(binary, "-a", addr, "-b", base, "-f", filepath.Join(storeDir, "urls.json"), "-delete-flush-interval", "1h")
	cmd.Env = []string{}
	logPath := filepath.Join(dir, "child.log")
	log, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { _ = cmd.Process.Kill() }()
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.After(10 * time.Second)
	for {
		resp, err := client.Get(base + "/unknown")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		select {
		case err := <-done:
			t.Fatalf("startup: %v", err)
		case <-deadline:
			t.Fatal("startup timeout")
		case <-time.After(20 * time.Millisecond):
		}
	}
	resp, err := client.Post(base+"/", "text/plain", strings.NewReader("https://example.test/failure"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, err)
	}
	cookies := resp.Cookies()
	if len(cookies) == 0 {
		t.Fatal("missing cookie")
	}
	parts := strings.Split(strings.TrimSpace(string(body)), "/")
	req, err := http.NewRequest(http.MethodDelete, base+"/api/user/urls", strings.NewReader(fmt.Sprintf("[%q]", parts[len(parts)-1])))
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookies[0])
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("delete status %d", resp.StatusCode)
	}
	if err := os.Rename(storeDir, filepath.Join(dir, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storeDir, []byte("blocking file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("process: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown timeout")
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "server stopped with error") || !strings.Contains(string(data), "flush URL deletions") {
		t.Fatalf("missing flush error in log: %s", data)
	}
}
