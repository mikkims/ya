package config

import (
	"flag"
	"os"
	"testing"
	"time"
)

func TestHTTPSPriority(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		env  string
		want bool
	}{
		{"default", nil, "", false}, {"flag", []string{"-s"}, "", true},
		{"flag false", []string{"-s=false"}, "", false}, {"env true", nil, "true", true},
		{"env false", []string{"-s"}, "false", false}, {"env overrides false", []string{"-s=false"}, "true", true},
		{"empty", []string{"-s"}, "", true}, {"invalid", []string{"-s"}, "invalid", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			oldFlags, oldArgs := flag.CommandLine, os.Args
			defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
			flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
			os.Args = append([]string{"shortener"}, tt.args...)
			t.Setenv("ENABLE_HTTPS", tt.env)
			if got := Load().EnableHTTPS; got != tt.want {
				t.Fatalf("EnableHTTPS = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestFileStoragePathPriority(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		envValue string
		want     string
	}{
		{name: "default", want: ""},
		{name: "flag", args: []string{"-f", "flag-storage.json"}, want: "flag-storage.json"},
		{name: "environment", args: []string{"-f", "flag-storage.json"}, envValue: "env-storage.json", want: "env-storage.json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			originalCommandLine := flag.CommandLine
			originalArgs := os.Args
			defer func() {
				flag.CommandLine = originalCommandLine
				os.Args = originalArgs
			}()

			flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
			os.Args = append([]string{"shortener"}, tt.args...)
			t.Setenv("FILE_STORAGE_PATH", tt.envValue)

			cfg := Load()
			if cfg.FileStoragePath != tt.want {
				t.Errorf("FileStoragePath = %q, want %q", cfg.FileStoragePath, tt.want)
			}
		})
	}
}

func TestDeleteSettingsFromEnvironment(t *testing.T) {
	originalCommandLine := flag.CommandLine
	originalArgs := os.Args
	defer func() {
		flag.CommandLine = originalCommandLine
		os.Args = originalArgs
	}()

	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	os.Args = []string{"shortener", "-delete-buffer-size", "10", "-delete-flush-interval", "2s"}
	t.Setenv("DELETE_BUFFER_SIZE", "25")
	t.Setenv("DELETE_FLUSH_INTERVAL", "750ms")

	cfg := Load()
	if cfg.DeleteBufferSize != 25 {
		t.Fatalf("DeleteBufferSize = %d, want 25", cfg.DeleteBufferSize)
	}
	if cfg.DeleteFlushInterval != 750*time.Millisecond {
		t.Fatalf("DeleteFlushInterval = %s, want 750ms", cfg.DeleteFlushInterval)
	}
}

func TestDatabaseDSNPriority(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		envValue string
		want     string
	}{
		{name: "default"},
		{name: "flag", args: []string{"-d", "postgres://flag"}, want: "postgres://flag"},
		{name: "environment", args: []string{"-d", "postgres://flag"}, envValue: "postgres://environment", want: "postgres://environment"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			originalCommandLine := flag.CommandLine
			originalArgs := os.Args
			defer func() {
				flag.CommandLine = originalCommandLine
				os.Args = originalArgs
			}()

			flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
			os.Args = append([]string{"shortener"}, tt.args...)
			t.Setenv("DATABASE_DSN", tt.envValue)

			cfg := Load()
			if cfg.DatabaseDSN != tt.want {
				t.Errorf("DatabaseDSN = %q, want %q", cfg.DatabaseDSN, tt.want)
			}
		})
	}
}

func TestAuditSettings(t *testing.T) {
	oldFlags, oldArgs := flag.CommandLine, os.Args
	defer func() { flag.CommandLine = oldFlags; os.Args = oldArgs }()
	for _, tt := range []struct {
		args                       []string
		fileEnv, urlEnv, file, url string
	}{
		{file: "", url: ""},
		{args: []string{"-audit-file", "flag-file", "-audit-url", "http://flag"}, file: "flag-file", url: "http://flag"},
		{args: []string{"-audit-file", "flag-file", "-audit-url", "http://flag"}, fileEnv: "env-file", urlEnv: "http://env", file: "env-file", url: "http://env"},
		{fileEnv: "env-file", file: "env-file"},
	} {
		flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
		os.Args = append([]string{"shortener"}, tt.args...)
		t.Setenv("AUDIT_FILE", tt.fileEnv)
		t.Setenv("AUDIT_URL", tt.urlEnv)
		cfg := Load()
		if cfg.AuditFile != tt.file || cfg.AuditURL != tt.url {
			t.Fatalf("got %q %q", cfg.AuditFile, cfg.AuditURL)
		}
	}
}

func TestJWTSecretEnvironment(t *testing.T) {
	oldFlags, oldArgs := flag.CommandLine, os.Args
	defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	os.Args = []string{"shortener"}
	t.Setenv("JWT_SECRET", "synthetic-key-for-configuration-test")
	if got := Load().JWTSecret; got != "synthetic-key-for-configuration-test" {
		t.Fatal("JWT_SECRET not loaded")
	}
}
