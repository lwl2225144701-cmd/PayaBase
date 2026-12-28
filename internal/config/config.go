package config

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime configuration for PayaBase.
type Config struct {
	Addr          string
	DataDir       string
	DBPath        string
	FilesDir      string
	SecretKey     []byte // 32-byte AES-256 key
	AccessToken   string
	CORSOrigins   []string
	OllamaBaseURL string
	MaxUploadSize int64
}

// Load reads configuration from optional .env file and environment variables.
func Load() (*Config, error) {
	_ = loadDotEnv(".env")

	dataDir := getEnv("PAYABASE_DATA_DIR", "./data")
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}

	filesDir := filepath.Join(absDataDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return nil, fmt.Errorf("create files dir: %w", err)
	}

	secretKey, err := loadOrCreateSecretKey(absDataDir, os.Getenv("PAYABASE_SECRET_KEY"))
	if err != nil {
		return nil, fmt.Errorf("init secret key: %w", err)
	}

	maxUploadMB := getEnvInt("PAYABASE_MAX_UPLOAD_MB", 32)
	if maxUploadMB <= 0 {
		maxUploadMB = 32
	}

	rawOrigins := getEnv(
		"PAYABASE_CORS_ORIGINS",
		"http://localhost:5173,http://127.0.0.1:5173,http://localhost:8080,http://127.0.0.1:8080",
	)
	var origins []string
	for _, o := range strings.Split(rawOrigins, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			origins = append(origins, o)
		}
	}

	return &Config{
		Addr:          getEnv("PAYABASE_ADDR", "127.0.0.1:8080"),
		DataDir:       absDataDir,
		DBPath:        filepath.Join(absDataDir, "payabase.db"),
		FilesDir:      filesDir,
		SecretKey:     secretKey,
		AccessToken:   strings.TrimSpace(os.Getenv("PAYABASE_ACCESS_TOKEN")),
		CORSOrigins:   origins,
		OllamaBaseURL: strings.TrimRight(getEnv("PAYABASE_OLLAMA_URL", "http://127.0.0.1:11434"), "/"),
		MaxUploadSize: int64(maxUploadMB) << 20,
	}, nil
}

func loadOrCreateSecretKey(dataDir, raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		return decodeSecretKey(raw)
	}

	secretPath := filepath.Join(dataDir, ".secret")
	if data, err := os.ReadFile(secretPath); err == nil {
		return decodeSecretKey(strings.TrimSpace(string(data)))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if err := os.WriteFile(secretPath, []byte(encoded+"\n"), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func decodeSecretKey(raw string) ([]byte, error) {
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, fmt.Errorf("PAYABASE_SECRET_KEY must decode to 32 bytes (hex or base64)")
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
	return scanner.Err()
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
