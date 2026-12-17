package config

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"strconv"
	"time"
)

const (
	// DefaultFileStoragePath путь к файлу хранилища по умолчанию.
	DefaultFileStoragePath = ""
	// DefaultDeleteBufferSize задаёт порог числа URL для сброса удалений по умолчанию.
	DefaultDeleteBufferSize = 100
	// DefaultDeleteFlushInterval интервал сброса удалений по умолчанию.
	DefaultDeleteFlushInterval = time.Second
)

// Config содержит параметры приложения.
type Config struct {
	// JWTSecret ключ подписи пользовательских токенов.
	JWTSecret string
	// AuditFile путь к файлу аудита.
	AuditFile string
	// AuditURL адрес HTTP-получателя аудита.
	AuditURL string
	// ServerAddress адрес HTTP-сервера.
	ServerAddress string
	// BaseURL базовый адрес коротких URL.
	BaseURL string
	// FileStoragePath путь к файлу хранилища.
	FileStoragePath string
	// DatabaseDSN строка подключения к базе данных.
	DatabaseDSN string
	// DeleteBufferSize задаёт порог числа URL для сброса накопленных удалений.
	DeleteBufferSize int
	// DeleteFlushInterval интервал сброса очереди удаления.
	DeleteFlushInterval time.Duration
	// EnableHTTPS включает HTTPS с временным самоподписанным сертификатом.
	EnableHTTPS bool
}

// Load загружает настройки файла, флагов и окружения в порядке возрастания приоритета.
func Load() (*Config, error) {
	defaults := Config{ServerAddress: "localhost:8080", BaseURL: "http://localhost:8080", FileStoragePath: DefaultFileStoragePath, DeleteBufferSize: DefaultDeleteBufferSize, DeleteFlushInterval: DefaultDeleteFlushInterval}
	flags := defaults
	var path string
	flag.StringVar(&path, "c", "", "configuration file")
	flag.StringVar(&path, "config", "", "configuration file")
	flag.StringVar(&flags.AuditFile, "audit-file", "", "audit log file")
	flag.StringVar(&flags.AuditURL, "audit-url", "", "audit HTTP receiver")
	flag.StringVar(&flags.ServerAddress, "a", defaults.ServerAddress, "address and port to run server")
	flag.BoolVar(&flags.EnableHTTPS, "s", false, "enable HTTPS")
	flag.StringVar(&flags.BaseURL, "b", defaults.BaseURL, "base address of the shortened URL")
	flag.StringVar(&flags.FileStoragePath, "f", defaults.FileStoragePath, "path to the URL storage file")
	flag.StringVar(&flags.DatabaseDSN, "d", "", "PostgreSQL connection string")
	flag.IntVar(&flags.DeleteBufferSize, "delete-buffer-size", defaults.DeleteBufferSize, "maximum number of URLs in a deletion batch")
	flag.DurationVar(&flags.DeleteFlushInterval, "delete-flush-interval", defaults.DeleteFlushInterval, "maximum delay before flushing URL deletions")
	flag.Parse()
	cfg := defaults
	path = getEnv("CONFIG", path)
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New("read configuration file failed")
		}
		var file struct {
			ServerAddress       string `json:"server_address"`
			BaseURL             string `json:"base_url"`
			FileStoragePath     string `json:"file_storage_path"`
			DatabaseDSN         string `json:"database_dsn"`
			EnableHTTPS         bool   `json:"enable_https"`
			AuditFile           string `json:"audit_file"`
			AuditURL            string `json:"audit_url"`
			JWTSecret           string `json:"jwt_secret"`
			DeleteBufferSize    int    `json:"delete_buffer_size"`
			DeleteFlushInterval string `json:"delete_flush_interval"`
		}
		file.ServerAddress, file.BaseURL = cfg.ServerAddress, cfg.BaseURL
		file.FileStoragePath, file.DeleteBufferSize = cfg.FileStoragePath, cfg.DeleteBufferSize
		file.DeleteFlushInterval = cfg.DeleteFlushInterval.String()
		// Unmarshal проверяет единственность документа; null не является объектом.
		var root json.RawMessage
		if json.Unmarshal(data, &root) != nil || len(root) == 0 || root[0] != '{' || json.Unmarshal(root, &file) != nil {
			return nil, errors.New("invalid configuration file")
		}
		interval, err := time.ParseDuration(file.DeleteFlushInterval)
		if err != nil || interval <= 0 || file.DeleteBufferSize <= 0 {
			return nil, errors.New("invalid deletion settings in configuration file")
		}
		cfg = Config{ServerAddress: file.ServerAddress, BaseURL: file.BaseURL, FileStoragePath: file.FileStoragePath, DatabaseDSN: file.DatabaseDSN, EnableHTTPS: file.EnableHTTPS, AuditFile: file.AuditFile, AuditURL: file.AuditURL, JWTSecret: file.JWTSecret, DeleteBufferSize: file.DeleteBufferSize, DeleteFlushInterval: interval}
	}
	flag.CommandLine.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "a":
			cfg.ServerAddress = flags.ServerAddress
		case "b":
			cfg.BaseURL = flags.BaseURL
		case "f":
			cfg.FileStoragePath = flags.FileStoragePath
		case "d":
			cfg.DatabaseDSN = flags.DatabaseDSN
		case "s":
			cfg.EnableHTTPS = flags.EnableHTTPS
		case "audit-file":
			cfg.AuditFile = flags.AuditFile
		case "audit-url":
			cfg.AuditURL = flags.AuditURL
		case "delete-buffer-size":
			cfg.DeleteBufferSize = flags.DeleteBufferSize
		case "delete-flush-interval":
			cfg.DeleteFlushInterval = flags.DeleteFlushInterval
		}
	})
	cfg.AuditFile = getEnv("AUDIT_FILE", cfg.AuditFile)
	cfg.AuditURL = getEnv("AUDIT_URL", cfg.AuditURL)
	cfg.JWTSecret = getEnv("JWT_SECRET", cfg.JWTSecret)
	cfg.ServerAddress = getEnv("SERVER_ADDRESS", cfg.ServerAddress)
	if enabled, err := strconv.ParseBool(os.Getenv("ENABLE_HTTPS")); err == nil {
		cfg.EnableHTTPS = enabled
	}
	cfg.BaseURL = getEnv("BASE_URL", cfg.BaseURL)
	cfg.FileStoragePath = getEnv("FILE_STORAGE_PATH", cfg.FileStoragePath)
	cfg.DatabaseDSN = getEnv("DATABASE_DSN", cfg.DatabaseDSN)
	cfg.DeleteBufferSize = getEnvInt("DELETE_BUFFER_SIZE", cfg.DeleteBufferSize)
	cfg.DeleteFlushInterval = getEnvDuration("DELETE_FLUSH_INTERVAL", cfg.DeleteFlushInterval)
	return &cfg, nil
}

func getEnvInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
