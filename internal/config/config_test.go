package config

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHTTPSPriority(t *testing.T) {
	clearConfigEnv(t)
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
			if got := mustLoad(t).EnableHTTPS; got != tt.want {
				t.Fatalf("EnableHTTPS = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestFileStoragePathPriority(t *testing.T) {
	clearConfigEnv(t)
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

			cfg := mustLoad(t)
			if cfg.FileStoragePath != tt.want {
				t.Errorf("FileStoragePath = %q, want %q", cfg.FileStoragePath, tt.want)
			}
		})
	}
}

func TestDeleteSettingsFromEnvironment(t *testing.T) {
	clearConfigEnv(t)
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

	cfg := mustLoad(t)
	if cfg.DeleteBufferSize != 25 {
		t.Fatalf("DeleteBufferSize = %d, want 25", cfg.DeleteBufferSize)
	}
	if cfg.DeleteFlushInterval != 750*time.Millisecond {
		t.Fatalf("DeleteFlushInterval = %s, want 750ms", cfg.DeleteFlushInterval)
	}
}

func TestDatabaseDSNPriority(t *testing.T) {
	clearConfigEnv(t)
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

			cfg := mustLoad(t)
			if cfg.DatabaseDSN != tt.want {
				t.Errorf("DatabaseDSN = %q, want %q", cfg.DatabaseDSN, tt.want)
			}
		})
	}
}

func TestAuditSettings(t *testing.T) {
	clearConfigEnv(t)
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
		cfg := mustLoad(t)
		if cfg.AuditFile != tt.file || cfg.AuditURL != tt.url {
			t.Fatalf("got %q %q", cfg.AuditFile, cfg.AuditURL)
		}
	}
}

func TestJWTSecretEnvironment(t *testing.T) {
	clearConfigEnv(t)
	oldFlags, oldArgs := flag.CommandLine, os.Args
	defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	os.Args = []string{"shortener"}
	t.Setenv("JWT_SECRET", "synthetic-key-for-configuration-test")
	if got := mustLoad(t).JWTSecret; got != "synthetic-key-for-configuration-test" {
		t.Fatal("JWT_SECRET not loaded")
	}
}

func mustLoad(t *testing.T) *Config {
	t.Helper()
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestJSONConfiguration(t *testing.T) {
	for _, key := range []string{"CONFIG", "SERVER_ADDRESS", "BASE_URL", "FILE_STORAGE_PATH", "DATABASE_DSN", "ENABLE_HTTPS", "AUDIT_FILE", "AUDIT_URL", "JWT_SECRET", "DELETE_BUFFER_SIZE", "DELETE_FLUSH_INTERVAL"} {
		t.Setenv(key, "")
	}
	oldFlags, oldArgs := flag.CommandLine, os.Args
	defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
	file := t.TempDir() + "/config.json"
	content := `{"server_address":"file-a","base_url":"file-b","file_storage_path":"file-f","database_dsn":"file-d","enable_https":true,"audit_file":"file-af","audit_url":"file-au","jwt_secret":"file-jwt","delete_buffer_size":23,"delete_flush_interval":"750ms","unknown":true}`
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		env  map[string]string
		want Config
	}{
		{"file", []string{"-c", file}, nil, Config{ServerAddress: "file-a", BaseURL: "file-b", FileStoragePath: "file-f", DatabaseDSN: "file-d", EnableHTTPS: true, AuditFile: "file-af", AuditURL: "file-au", JWTSecret: "file-jwt", DeleteBufferSize: 23, DeleteFlushInterval: 750 * time.Millisecond}},
		{"flags", []string{"-config", file, "-a", "flag-a", "-b=", "-f", "flag-f", "-d", "flag-d", "-s=false", "-audit-file", "flag-af", "-audit-url", "flag-au", "-delete-buffer-size", "9", "-delete-flush-interval", "2s"}, nil, Config{ServerAddress: "flag-a", BaseURL: "", FileStoragePath: "flag-f", DatabaseDSN: "flag-d", EnableHTTPS: false, AuditFile: "flag-af", AuditURL: "flag-au", JWTSecret: "file-jwt", DeleteBufferSize: 9, DeleteFlushInterval: 2 * time.Second}},
		{"environment", []string{"-c", "missing", "-a", "flag", "-s"}, map[string]string{"CONFIG": file, "SERVER_ADDRESS": "env-a", "BASE_URL": "env-b", "FILE_STORAGE_PATH": "env-f", "DATABASE_DSN": "env-d", "ENABLE_HTTPS": "false", "AUDIT_FILE": "env-af", "AUDIT_URL": "env-au", "JWT_SECRET": "env-jwt", "DELETE_BUFFER_SIZE": "8", "DELETE_FLUSH_INTERVAL": "3s"}, Config{ServerAddress: "env-a", BaseURL: "env-b", FileStoragePath: "env-f", DatabaseDSN: "env-d", EnableHTTPS: false, AuditFile: "env-af", AuditURL: "env-au", JWTSecret: "env-jwt", DeleteBufferSize: 8, DeleteFlushInterval: 3 * time.Second}},
		{"invalid environment", []string{"-c", file}, map[string]string{"ENABLE_HTTPS": "wrong", "DELETE_BUFFER_SIZE": "-1", "DELETE_FLUSH_INTERVAL": "bad"}, Config{ServerAddress: "file-a", BaseURL: "file-b", FileStoragePath: "file-f", DatabaseDSN: "file-d", EnableHTTPS: true, AuditFile: "file-af", AuditURL: "file-au", JWTSecret: "file-jwt", DeleteBufferSize: 23, DeleteFlushInterval: 750 * time.Millisecond}},
		{"last alias", []string{"-c", "missing", "-config", file}, nil, Config{ServerAddress: "file-a", BaseURL: "file-b", FileStoragePath: "file-f", DatabaseDSN: "file-d", EnableHTTPS: true, AuditFile: "file-af", AuditURL: "file-au", JWTSecret: "file-jwt", DeleteBufferSize: 23, DeleteFlushInterval: 750 * time.Millisecond}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
			os.Args = append([]string{"shortener"}, tc.args...)
			got := mustLoad(t)
			if *got != tc.want {
				t.Fatalf("got %+v, want %+v", *got, tc.want)
			}
		})
	}
}

func TestJSONDefaultsAndErrors(t *testing.T) {
	for _, key := range []string{"CONFIG", "SERVER_ADDRESS", "BASE_URL", "FILE_STORAGE_PATH", "DATABASE_DSN", "ENABLE_HTTPS", "AUDIT_FILE", "AUDIT_URL", "JWT_SECRET", "DELETE_BUFFER_SIZE", "DELETE_FLUSH_INTERVAL"} {
		t.Setenv(key, "")
	}
	oldFlags, oldArgs := flag.CommandLine, os.Args
	defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
	file := t.TempDir() + "/config.json"
	for _, tc := range []struct {
		name, content string
		bad           bool
	}{
		{"partial", `{"server_address":null,"enable_https":false,"base_url":""}`, false},
		{"null", `null`, true}, {"array", `[]`, true}, {"syntax", `{"jwt_secret":"synthetic-secret"`, true},
		{"wrong type", `{"database_dsn":"synthetic-secret","enable_https":"synthetic-secret"}`, true},
		{"trailing", `{} {}`, true}, {"zero buffer", `{"delete_buffer_size":0}`, true},
		{"negative duration", `{"delete_flush_interval":"-1s"}`, true}, {"bad duration", `{"delete_flush_interval":"synthetic-secret"}`, true},
		{"number duration", `{"delete_flush_interval":123}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
			os.Args = []string{"shortener", "-c", file, "-delete-buffer-size", "3"}
			cfg, err := Load()
			if tc.bad {
				if err == nil {
					t.Fatal("expected error")
				}
				if strings.Contains(err.Error(), "synthetic-secret") {
					t.Fatal("secret in error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ServerAddress != "localhost:8080" || cfg.BaseURL != "" || cfg.EnableHTTPS || cfg.DeleteFlushInterval != time.Second || cfg.DeleteBufferSize != 3 {
				t.Fatalf("unexpected defaults: %+v", cfg)
			}
		})
	}
	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	os.Args = []string{"shortener", "-c", file + "-missing"}
	if _, err := Load(); err == nil {
		t.Fatal("missing file accepted")
	}
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"CONFIG", "SERVER_ADDRESS", "BASE_URL", "FILE_STORAGE_PATH", "DATABASE_DSN", "ENABLE_HTTPS", "AUDIT_FILE", "AUDIT_URL", "JWT_SECRET", "DELETE_BUFFER_SIZE", "DELETE_FLUSH_INTERVAL"} {
		t.Setenv(key, "")
	}
}
