package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/mikkims/ya/internal/config"
	"github.com/mikkims/ya/internal/storage"
	"github.com/rs/zerolog"
)

func TestPrintBuildInfo(t *testing.T) {
	originalVersion, originalDate, originalCommit := buildVersion, buildDate, buildCommit
	t.Cleanup(func() { buildVersion, buildDate, buildCommit = originalVersion, originalDate, originalCommit })

	for _, tt := range []struct {
		name, version, date, commit, want string
	}{
		{"empty", "", "", "", "Build version: N/A\nBuild date: N/A\nBuild commit: N/A\n"},
		{"set", "1.2.3", "2026-12-02", "abc123", "Build version: 1.2.3\nBuild date: 2026-12-02\nBuild commit: abc123\n"},
		{"empty version", "", "date", "commit", "Build version: N/A\nBuild date: date\nBuild commit: commit\n"},
		{"empty date", "version", "", "commit", "Build version: version\nBuild date: N/A\nBuild commit: commit\n"},
		{"empty commit", "version", "date", "", "Build version: version\nBuild date: date\nBuild commit: N/A\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			buildVersion, buildDate, buildCommit = tt.version, tt.date, tt.commit
			var output bytes.Buffer
			if err := printBuildInfo(&output); err != nil {
				t.Fatal(err)
			}
			if got := output.String(); got != tt.want {
				t.Errorf("printBuildInfo() = %q, want %q", got, tt.want)
			}
			if buildVersion != tt.version || buildDate != tt.date || buildCommit != tt.commit {
				t.Error("printBuildInfo changed build metadata")
			}
		})
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestPrintBuildInfoWriteError(t *testing.T) {
	if err := printBuildInfo(errorWriter{}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("printBuildInfo() error = %v, want %v", err, io.ErrClosedPipe)
	}
}

func TestReportBuildInfoWriteError(t *testing.T) {
	var diagnostics bytes.Buffer
	reportBuildInfo(errorWriter{}, &diagnostics)
	if got, want := diagnostics.String(), "print build info: io: read/write on closed pipe\n"; got != want {
		t.Fatalf("diagnostic = %q, want %q", got, want)
	}
}

func TestReportBuildInfoBothWritersFail(t *testing.T) {
	reportBuildInfo(errorWriter{}, errorWriter{})
}

func TestBuildStorageFallback(t *testing.T) {
	tests := []struct {
		name     string
		filePath string
		wantFile bool
	}{
		{name: "memory"},
		{name: "file", filePath: filepath.Join(t.TempDir(), "urls.json"), wantFile: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, db, err := buildStorage(context.Background(), &config.Config{FileStoragePath: tt.filePath}, zerolog.Nop())
			if err != nil {
				t.Fatalf("buildStorage() error = %v", err)
			}
			if db != nil {
				t.Fatal("buildStorage() database must be nil without DSN")
			}

			_, isFile := got.(*storage.File)
			if isFile != tt.wantFile {
				t.Errorf("buildStorage() file storage = %v, want %v", isFile, tt.wantFile)
			}
		})
	}
}

func TestBuildAudit(t *testing.T) {
	for _, tt := range []struct {
		name, file, url   string
		wantFile, wantErr bool
	}{
		{name: "disabled"},
		{name: "file", file: "audit.log", wantFile: true},
		{name: "http", url: "http://localhost:1234"},
		{name: "both", file: "audit.log", url: "http://localhost:1234", wantFile: true},
		{name: "invalid URL", file: "audit.log", url: "invalid", wantErr: true},
		{name: "invalid file", file: "missing/audit.log", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := ""
			if tt.file != "" {
				path = filepath.Join(t.TempDir(), tt.file)
			}
			publisher, file, err := buildAudit(&config.Config{AuditFile: path, AuditURL: tt.url}, zerolog.Nop())
			if (err != nil) != tt.wantErr || (file != nil) != tt.wantFile {
				t.Fatalf("publisher=%v file=%v err=%v", publisher, file, err)
			}
			if publisher != nil {
				if err := publisher.Close(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if file != nil {
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestJWTKey(t *testing.T) {
	if _, err := jwtKey("short"); err == nil {
		t.Fatal("short key accepted")
	}
	configured := "0123456789abcdef0123456789abcdef"
	key, err := jwtKey(configured)
	if err != nil || string(key) != configured {
		t.Fatal("configured key", err)
	}
	a, err := jwtKey("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := jwtKey("")
	if err != nil || len(a) != 32 || len(b) != 32 || bytes.Equal(a, b) {
		t.Fatal("temporary keys", err)
	}
}
