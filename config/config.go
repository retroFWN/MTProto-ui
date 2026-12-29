package config

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Host           string
	Port           int
	BaseDir        string
	DBPath         string
	DataDir        string
	SecretKey      string
	DefaultUser    string
	DefaultPass    string
	TokenExpiry    int // minutes
	DefaultBackend string
	ContainerPfx   string
	StatsInterval  int      // seconds
	Domain         string   // if set, enables auto-SSL via Let's Encrypt
	DockerHostIP   string   // IP to reach Docker host from inside container
	DataHostPath   string   // Host path to data dir (for volume mounts from DinD)
	TrustedProxies []string // nil = do not trust proxy forwarding headers
}

func Load() *Config {
	base := baseDir()
	dataDir := envOr("DATA_DIR", filepath.Join(base, "data"))
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		log.Printf("Warning: failed to create data directory %s: %v", dataDir, err)
	}

	port := envInt("PANEL_PORT", 8080)
	if port < 1 || port > 65535 {
		log.Printf("Warning: invalid PANEL_PORT %d, falling back to 8080", port)
		port = 8080
	}

	statsInterval := envInt("STATS_INTERVAL", 10)
	if statsInterval < 1 {
		statsInterval = 10
	}

	tokenExpiry := envInt("TOKEN_EXPIRY_MINUTES", 360)
	if tokenExpiry < 1 {
		tokenExpiry = 360
	}

	var trustedProxies []string
	if raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				trustedProxies = append(trustedProxies, p)
			}
		}
	}

	return &Config{
		Host:           envOr("PANEL_HOST", "0.0.0.0"),
		Port:           port,
		BaseDir:        base,
		DBPath:         envOr("DB_PATH", filepath.Join(dataDir, "mtproxy.db")),
		DataDir:        dataDir,
		SecretKey:      loadOrCreateSecret(filepath.Join(dataDir, ".secret_key")),
		DefaultUser:    envOr("PANEL_DEFAULT_USER", "admin"),
		DefaultPass:    envOr("PANEL_DEFAULT_PASS", "admin"),
		TokenExpiry:    tokenExpiry,
		DefaultBackend: envOr("PROXY_BACKEND", "official"),
		ContainerPfx:   "mtproxy-",
		StatsInterval:  statsInterval,
		Domain:         strings.TrimSpace(os.Getenv("PANEL_DOMAIN")),
		DockerHostIP:   envOr("DOCKER_HOST_IP", "127.0.0.1"),
		DataHostPath:   os.Getenv("DATA_HOST_PATH"),
		TrustedProxies: trustedProxies,
	}
}

func baseDir() string {
	// Use working directory — works correctly with both "go run" and compiled binary
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func loadOrCreateSecret(path string) string {
	if key := strings.TrimSpace(os.Getenv("SECRET_KEY")); key != "" {
		return key
	}
	data, err := os.ReadFile(path)
	if err == nil {
		s := strings.TrimSpace(string(data))
		if len(s) >= 32 {
			return s
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("Failed to generate secret key: %v", err)
	}
	key := hex.EncodeToString(b)
	if err := os.WriteFile(path, []byte(key), 0600); err != nil {
		log.Printf("Warning: failed to persist secret key to %s: %v", path, err)
	}
	return key
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return fallback
}
