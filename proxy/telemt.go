package proxy

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const telemtImage = "telemt-local"

// TelemtBackend wraps the telemt Rust-based MTProto proxy.
type TelemtBackend struct{}

func (b *TelemtBackend) Info() BackendInfo {
	return BackendInfo{
		ID:          "telemt",
		Name:        "telemt (Rust)",
		Lang:        "Rust",
		Image:       telemtImage,
		Description: "be_telemt_desc",
		Features: []Feature{
			{"be_feat_basic_proxy", true},
			{"be_feat_fake_tls_v2", true},
			{"be_feat_multi_secret", true},
			{"be_feat_auto_config", true},
			{"be_feat_per_user_stats", true},
			{"be_feat_prometheus", true},
			{"be_feat_management_api", true},
			{"be_feat_dynamic_secrets", true},
			{"be_feat_device_limit", true},
			{"be_feat_anti_replay", true},
		},
	}
}

// TelemtAPIPort returns the host port for the management API for a given proxy port.
func TelemtAPIPort(proxyPort int) int {
	return proxyPort + 10000
}

// TelemtMetricsPort returns the host port for Prometheus metrics.
func TelemtMetricsPort(proxyPort int) int {
	return proxyPort + 20000
}

// generateConfigTOML creates a telemt config.toml with users and settings.
func generateConfigTOML(port int, clients []ClientEntry, domain string, adTag string) string {
	var sb strings.Builder

	sb.WriteString("[general]\n")
	sb.WriteString("use_middle_proxy = true\n")
	if adTag != "" {
		sb.WriteString(fmt.Sprintf("ad_tag = %s\n", strconv.Quote(adTag)))
	}
	sb.WriteString("log_level = \"normal\"\n\n")

	sb.WriteString("[general.modes]\n")
	sb.WriteString("classic = true\n")
	sb.WriteString("secure = true\n")
	sb.WriteString("tls = true\n\n")

	sb.WriteString("[general.telemetry]\n")
	sb.WriteString("core_enabled = true\n")
	sb.WriteString("user_enabled = true\n")
	sb.WriteString("me_level = \"normal\"\n\n")

	sb.WriteString("[server]\n")
	sb.WriteString(fmt.Sprintf("port = %d\n", port))
	sb.WriteString(fmt.Sprintf("metrics_port = %d\n", TelemtMetricsPort(port)))
	sb.WriteString("metrics_whitelist = [\"127.0.0.0/8\", \"172.16.0.0/12\", \"10.0.0.0/8\", \"192.168.0.0/16\", \"::1/128\"]\n\n")

	sb.WriteString("[server.api]\n")
	sb.WriteString("enabled = true\n")
	sb.WriteString(fmt.Sprintf("listen = \"0.0.0.0:%d\"\n", TelemtAPIPort(port)))
	sb.WriteString("whitelist = [\"127.0.0.0/8\", \"172.16.0.0/12\", \"10.0.0.0/8\", \"192.168.0.0/16\", \"::1/128\"]\n")
	sb.WriteString("minimal_runtime_enabled = true\n")
	sb.WriteString("runtime_edge_enabled = true\n")
	sb.WriteString("read_only = false\n\n")

	sb.WriteString("[[server.listeners]]\n")
	sb.WriteString("ip = \"0.0.0.0\"\n\n")

	sb.WriteString("[censorship]\n")
	if strings.TrimSpace(domain) == "" {
		domain = "google.com"
	}
	sb.WriteString(fmt.Sprintf("tls_domain = %s\n", strconv.Quote(domain)))
	sb.WriteString("mask = true\n")
	sb.WriteString("tls_emulation = true\n")
	sb.WriteString("tls_front_dir = \"/etc/telemt/tlsfront\"\n\n")

	sb.WriteString("[access.users]\n")
	for _, cl := range clients {
		sb.WriteString(fmt.Sprintf("user_%d = %s\n", cl.ID, strconv.Quote(ExtractKey(cl.Secret))))
	}

	var quotas, expirations []string
	for _, cl := range clients {
		if cl.TrafficLimit > 0 {
			quotas = append(quotas, fmt.Sprintf("user_%d = %d", cl.ID, cl.TrafficLimit))
		}
		if cl.ExpiryTime > 0 {
			exp := time.Unix(cl.ExpiryTime, 0).UTC().Format(time.RFC3339)
			expirations = append(expirations, fmt.Sprintf("user_%d = %s", cl.ID, strconv.Quote(exp)))
		}
	}
	if len(quotas) > 0 {
		sb.WriteString("\n[access.user_data_quota]\n")
		for _, q := range quotas {
			sb.WriteString(q + "\n")
		}
	}
	if len(expirations) > 0 {
		sb.WriteString("\n[access.user_expirations]\n")
		for _, e := range expirations {
			sb.WriteString(e + "\n")
		}
	}

	return sb.String()
}

// DataHostPath is the host-side path to the data directory.
// Set via DATA_HOST_PATH env when running inside Docker (DinD via socket).
var DataHostPath string

func telemtConfigDir(containerName string) string {
	dir := DataDir
	if dir == "" {
		dir = "data"
	}
	return filepath.Join(dir, "telemt", containerName)
}

func writeTelemtConfig(containerName string, port int, clients []ClientEntry, domain, adTag string) (string, error) {
	configDir := telemtConfigDir(containerName)
	if err := os.MkdirAll(configDir, 0750); err != nil {
		return "", fmt.Errorf("failed to create telemt config dir: %w", err)
	}
	configPath := filepath.Join(configDir, "telemt.toml")
	configContent := generateConfigTOML(port, clients, domain, adTag)
	if err := os.WriteFile(configPath, []byte(configContent), 0640); err != nil {
		return "", fmt.Errorf("failed to write telemt config: %w", err)
	}
	return configDir, nil
}

func (b *TelemtBackend) BuildRunArgs(containerName string, port int, clients []ClientEntry, domain string, adTag string) []string {
	configDir, err := writeTelemtConfig(containerName, port, clients, domain, adTag)
	if err != nil {
		log.Printf("ERROR: %v", err)
	}

	// Resolve the volume mount path for the host
	var hostConfigDir string
	if DataHostPath != "" {
		// Running in Docker: use the known host path
		hostConfigDir = filepath.Join(DataHostPath, "telemt", containerName)
	} else {
		// Running directly on host
		hostConfigDir, _ = filepath.Abs(configDir)
	}

	args := []string{
		"run", "-d",
		"--name", containerName,
		"--restart", "unless-stopped",
		"--network", "host",
		"--user", "root",
		"--ulimit", "nofile=65536:65536",
		"-e", "RUST_LOG=info",
		"-v", fmt.Sprintf("%s:/etc/telemt", hostConfigDir),
		telemtImage,
		"/etc/telemt/telemt.toml",
	}
	return args
}

func (b *TelemtBackend) PullImage() error {
	log.Printf("Building telemt image (this may take several minutes)...")
	out, err := dockerCmd(20*time.Minute, "build", "-t", telemtImage, "https://github.com/telemt/telemt.git")
	if err != nil {
		return fmt.Errorf("docker build failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	log.Printf("telemt image built successfully")
	return nil
}

// ── UserManager interface ───────────────────────────────────────────────

func (b *TelemtBackend) AddUser(proxyPort int, username, secret string, maxConns int, quotaBytes int64, expiryUnix int64) error {
	apiPort := TelemtAPIPort(proxyPort)
	return telemtAddUser(apiPort, username, secret, maxConns, quotaBytes, expiryUnix)
}

func (b *TelemtBackend) RemoveUser(proxyPort int, username string) error {
	apiPort := TelemtAPIPort(proxyPort)
	return telemtRemoveUser(apiPort, username)
}

func (b *TelemtBackend) ListUsers(proxyPort int) ([]UserStats, error) {
	apiPort := TelemtAPIPort(proxyPort)
	return telemtListUsers(apiPort)
}

func (b *TelemtBackend) GetSummary(proxyPort int) (*ProxySummary, error) {
	apiPort := TelemtAPIPort(proxyPort)
	return telemtGetSummary(apiPort)
}

// UpdateTelemtConfig regenerates the telemt config file on disk.
// This ensures container restarts pick up the current user list.
func UpdateTelemtConfig(proxyID uint, port int, clients []ClientEntry, domain string, adTag string) {
	containerName := ContainerName(proxyID)
	if _, err := writeTelemtConfig(containerName, port, clients, domain, adTag); err != nil {
		log.Printf("Warning: %v", err)
	}
}

// RemoveTelemtConfig deletes the on-disk telemt config directory for a proxy.
func RemoveTelemtConfig(proxyID uint) {
	configDir := telemtConfigDir(ContainerName(proxyID))
	if err := os.RemoveAll(configDir); err != nil {
		log.Printf("Warning: failed to remove telemt config dir %s: %v", configDir, err)
	}
}

type telemtSyncEntry struct {
	seq    uint64
	cancel context.CancelFunc
}

var (
	telemtSyncMu      sync.Mutex
	telemtSyncSeq     uint64
	telemtSyncCancels = map[uint]telemtSyncEntry{}
)

func cancelTelemtSync(proxyID uint) {
	telemtSyncMu.Lock()
	entry, ok := telemtSyncCancels[proxyID]
	if ok {
		delete(telemtSyncCancels, proxyID)
	}
	telemtSyncMu.Unlock()
	if ok {
		entry.cancel()
	}
}

func cancelAllTelemtSyncs() {
	telemtSyncMu.Lock()
	entries := make([]telemtSyncEntry, 0, len(telemtSyncCancels))
	for id, entry := range telemtSyncCancels {
		entries = append(entries, entry)
		delete(telemtSyncCancels, id)
	}
	telemtSyncMu.Unlock()
	for _, entry := range entries {
		entry.cancel()
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// startTelemtSync cancels any previous sync for proxyID and starts a cancellable
// background worker to re-apply per-user quotas/expirations once telemt API is ready.
func startTelemtSync(proxyID uint, proxyPort int, clients []ClientEntry) {
	hasLimits := false
	for _, cl := range clients {
		if cl.TrafficLimit > 0 || cl.ExpiryTime > 0 {
			hasLimits = true
			break
		}
	}
	if !hasLimits {
		cancelTelemtSync(proxyID)
		return
	}

	// Copy clients slice so caller mutations cannot race with the sync worker.
	clientsCopy := make([]ClientEntry, len(clients))
	copy(clientsCopy, clients)

	ctx, cancel := context.WithCancel(context.Background())

	telemtSyncMu.Lock()
	if prev, ok := telemtSyncCancels[proxyID]; ok {
		prev.cancel()
	}
	telemtSyncSeq++
	seq := telemtSyncSeq
	telemtSyncCancels[proxyID] = telemtSyncEntry{seq: seq, cancel: cancel}
	telemtSyncMu.Unlock()

	go func() {
		defer func() {
			cancel()
			telemtSyncMu.Lock()
			if cur, ok := telemtSyncCancels[proxyID]; ok && cur.seq == seq {
				delete(telemtSyncCancels, proxyID)
			}
			telemtSyncMu.Unlock()
		}()
		syncTelemtUsersAfterStart(ctx, proxyPort, clientsCopy)
	}()
}

// syncTelemtUsersAfterStart waits for the telemt API to become available,
// then re-applies quotas and expiry for users that have them.
func syncTelemtUsersAfterStart(ctx context.Context, proxyPort int, clients []ClientEntry) {
	apiPort := TelemtAPIPort(proxyPort)

	// Wait for API with increasing backoff (up to ~2 minutes).
	delays := []time.Duration{2, 2, 3, 3, 5, 5, 10, 10, 15, 15, 20, 30}
	for _, d := range delays {
		if !sleepWithContext(ctx, d*time.Second) {
			return
		}
		if _, err := telemtListUsers(apiPort); err == nil {
			applyUserSync(ctx, apiPort, proxyPort, clients)
			return
		}
	}

	log.Printf("ERROR: telemt API not ready after 2min for port %d — retrying for 10 more minutes", proxyPort)
	for i := 0; i < 20; i++ {
		if !sleepWithContext(ctx, 30*time.Second) {
			return
		}
		if _, err := telemtListUsers(apiPort); err == nil {
			log.Printf("telemt API finally ready for port %d, syncing users...", proxyPort)
			applyUserSync(ctx, apiPort, proxyPort, clients)
			return
		}
	}
	log.Printf("CRITICAL: telemt API never became ready for port %d after 12min", proxyPort)
}

func applyUserSync(ctx context.Context, apiPort, proxyPort int, clients []ClientEntry) {
	synced := 0
	for _, cl := range clients {
		if ctx.Err() != nil {
			return
		}
		if cl.TrafficLimit > 0 || cl.ExpiryTime > 0 {
			username := fmt.Sprintf("user_%d", cl.ID)
			if err := telemtRemoveUser(apiPort, username); err != nil {
				log.Printf("Warning: telemt remove %s failed during sync: %v", username, err)
			}
			if ctx.Err() != nil {
				return
			}
			if err := telemtAddUser(apiPort, username, cl.Secret, 0, cl.TrafficLimit, cl.ExpiryTime); err != nil {
				log.Printf("Warning: telemt add %s failed during sync: %v", username, err)
				continue
			}
			synced++
		}
	}
	if synced > 0 {
		log.Printf("Synced %d user(s) with quotas/expiry for port %d", synced, proxyPort)
	}
}
