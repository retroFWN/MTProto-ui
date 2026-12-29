package proxy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"mtproxy-panel/database"
)

var (
	ContainerPfx = "mtproxy-"
	DataDir      = "data"
)

func ContainerName(proxyID uint) string {
	return fmt.Sprintf("%s%d", ContainerPfx, proxyID)
}

func dockerCmd(timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return exec.CommandContext(ctx, "docker", args...).CombinedOutput()
}

func dockerOutput(timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return exec.CommandContext(ctx, "docker", args...).Output()
}

// ── Secret generation ────────────────────────────────────────────────────

func randomHex16() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("crypto/rand failed: %v", err)
	}
	return hex.EncodeToString(b)
}

// GenerateSecret creates a cryptographically random 32-hex-char (16-byte) secret.
func GenerateSecret(_ string) string {
	return randomHex16()
}

// GenerateSecretForBackend creates a secret appropriate for the target backend:
//   - "telemt": true Fake-TLS secret: "ee" + 32-hex random key + hex(domain)
//   - "official": 32-hex (16-byte) random key required by telegrammessenger/proxy
func GenerateSecretForBackend(backend, fakeTLSDomain string) string {
	key := randomHex16()
	if backend == "telemt" {
		domain := strings.TrimSpace(fakeTLSDomain)
		if domain == "" {
			domain = "google.com"
		}
		return "ee" + key + hex.EncodeToString([]byte(domain))
	}
	return key
}

// BuildTgLink generates the tg:// proxy link.
func BuildTgLink(serverIP string, port int, secret, backend, domain string) string {
	linkSecret := secret
	// Keep dynamic domain in sync for telemt Fake-TLS secrets (>32 hex chars).
	// Legacy 32-char secrets are preserved as-is for backward compatibility.
	if backend == "telemt" && len(secret) > 32 && strings.TrimSpace(domain) != "" {
		linkSecret = "ee" + ExtractKey(secret) + hex.EncodeToString([]byte(strings.TrimSpace(domain)))
	}
	return fmt.Sprintf("tg://proxy?server=%s&port=%d&secret=%s", serverIP, port, linkSecret)
}

func maskSecretArgs(args []string) string {
	masked := make([]string, len(args))
	copy(masked, args)
	for i := 0; i < len(masked); i++ {
		if strings.HasPrefix(masked[i], "SECRET=") {
			val := strings.TrimPrefix(masked[i], "SECRET=")
			if len(val) > 6 {
				masked[i] = "SECRET=" + val[:6] + "***"
			} else {
				masked[i] = "SECRET=***"
			}
		} else if masked[i] == "-S" && i+1 < len(masked) {
			val := masked[i+1]
			if len(val) > 6 {
				masked[i+1] = val[:6] + "***"
			} else {
				masked[i+1] = "***"
			}
			i++
		} else if strings.Contains(masked[i], " -S ") {
			// Mask inline -S <32-hex> flags inside shell scripts
			parts := strings.Split(masked[i], " -S ")
			for j := 1; j < len(parts); j++ {
				tok := parts[j]
				end := strings.IndexAny(tok, " \t\n")
				if end == -1 {
					end = len(tok)
				}
				secret := tok[:end]
				if len(secret) > 6 {
					parts[j] = secret[:6] + "***" + tok[end:]
				} else {
					parts[j] = "***" + tok[end:]
				}
			}
			masked[i] = strings.Join(parts, " -S ")
		}
	}
	return strings.Join(masked, " ")
}

// ── Container lifecycle ──────────────────────────────────────────────────

func StartProxy(proxyID uint, port int, clients []ClientEntry, domain string, backendID string, adTag string) (string, error) {
	if len(clients) == 0 {
		return "", fmt.Errorf("no secrets provided")
	}

	name := ContainerName(proxyID)
	StopProxy(proxyID)

	backend := GetBackend(backendID)

	// Auto-pull image if missing
	img := backend.Info().Image
	if out, _ := dockerOutput(10*time.Second, "images", "-q", img); len(strings.TrimSpace(string(out))) == 0 {
		log.Printf("Image %s not found, pulling...", img)
		if err := backend.PullImage(); err != nil {
			return "", fmt.Errorf("failed to pull image %s: %w", img, err)
		}
	}

	args := backend.BuildRunArgs(name, port, clients, domain, adTag)
	if len(args) == 0 {
		return "", fmt.Errorf("backend returned empty run args")
	}
	log.Printf("Starting container: docker %s", maskSecretArgs(args))

	out, err := dockerCmd(30*time.Second, args...)
	if err != nil {
		return "", fmt.Errorf("docker run failed: %s", strings.TrimSpace(string(out)))
	}

	containerID := strings.TrimSpace(string(out))
	shortID := containerID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	log.Printf("Started container %s (ID: %s) with %d secret(s) [%s]",
		name, shortID, len(clients), backend.Info().Name)

	// For telemt: sync user quotas/expiry after container is ready
	if backendID == "telemt" {
		go syncTelemtUsersAfterStart(port, clients)
	}

	return containerID, nil
}

func StopProxy(proxyID uint) {
	name := ContainerName(proxyID)
	_, _ = dockerCmd(10*time.Second, "stop", "-t", "2", name)
	_, _ = dockerCmd(10*time.Second, "rm", "-f", name)
}

func RestartProxy(proxyID uint, port int, clients []ClientEntry, domain string, backendID string, adTag string) (string, error) {
	return StartProxy(proxyID, port, clients, domain, backendID, adTag)
}

// ClientEntriesFromDB converts database clients to ClientEntry slice.
func ClientEntriesFromDB(clients []database.Client) []ClientEntry {
	entries := make([]ClientEntry, len(clients))
	for i, cl := range clients {
		entries[i] = ClientEntry{
			ID:           cl.ID,
			Secret:       cl.Secret,
			TrafficLimit: cl.TrafficLimit,
			ExpiryTime:   cl.ExpiryTime,
		}
	}
	return entries
}

// RefreshConfig regenerates the telemt config file from current DB state.
// No-op for non-telemt backends.
func RefreshConfig(p *database.Proxy) {
	if p.Backend != "telemt" {
		return
	}
	dbClients := database.GetEnabledClients(p.ID)
	entries := ClientEntriesFromDB(dbClients)
	UpdateTelemtConfig(p.ID, p.Port, entries, p.FakeTLSDomain, p.AdTag)
}

// ── Container info ───────────────────────────────────────────────────────

type ContainerStatus struct {
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
	Running   bool   `json:"running"`
}

func GetContainerStatus(proxyID uint) ContainerStatus {
	name := ContainerName(proxyID)
	out, err := dockerOutput(
		5*time.Second,
		"inspect", "--format",
		"{{.State.Status}}|{{.State.StartedAt}}|{{.State.Running}}",
		name,
	)
	if err != nil {
		return ContainerStatus{Status: "stopped"}
	}

	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	status := ContainerStatus{Status: parts[0]}
	if len(parts) > 1 {
		status.StartedAt = parts[1]
	}
	if len(parts) > 2 {
		status.Running = parts[2] == "true"
	}
	return status
}

// GetContainerStatuses inspects all given proxy containers in a single docker CLI call.
func GetContainerStatuses(proxyIDs []uint) map[uint]ContainerStatus {
	result := make(map[uint]ContainerStatus, len(proxyIDs))
	if len(proxyIDs) == 0 {
		return result
	}

	nameToID := make(map[string]uint, len(proxyIDs))
	args := make([]string, 0, len(proxyIDs)+3)
	args = append(args, "inspect", "--format", "{{.Name}}|{{.State.Status}}|{{.State.StartedAt}}|{{.State.Running}}")
	for _, id := range proxyIDs {
		name := ContainerName(id)
		nameToID[name] = id
		result[id] = ContainerStatus{Status: "stopped"}
		args = append(args, name)
	}

	// docker inspect writes found containers to stdout even when missing ones cause non-zero exit
	out, _ := dockerOutput(5*time.Second, args...)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}
		cname := strings.TrimPrefix(parts[0], "/")
		if id, ok := nameToID[cname]; ok {
			result[id] = ContainerStatus{
				Status:    parts[1],
				StartedAt: parts[2],
				Running:   parts[3] == "true",
			}
		}
	}
	return result
}

type ContainerStats struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
	NetRx  string `json:"net_rx"`
	NetTx  string `json:"net_tx"`
}

func GetContainerStats(proxyID uint) ContainerStats {
	name := ContainerName(proxyID)
	out, err := dockerOutput(
		10*time.Second,
		"stats", "--no-stream", "--format",
		"{{.CPUPerc}}|{{.MemUsage}}|{{.NetIO}}",
		name,
	)
	if err != nil {
		return ContainerStats{CPU: "0%", Memory: "0", NetRx: "0B", NetTx: "0B"}
	}

	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	stats := ContainerStats{
		CPU:    strings.TrimSpace(parts[0]),
		Memory: "0",
		NetRx:  "0B",
		NetTx:  "0B",
	}
	if len(parts) > 1 {
		stats.Memory = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 {
		netParts := strings.Split(parts[2], " / ")
		stats.NetRx = strings.TrimSpace(netParts[0])
		if len(netParts) > 1 {
			stats.NetTx = strings.TrimSpace(netParts[1])
		}
	}
	return stats
}

func GetContainerLogs(proxyID uint, tail int) string {
	if tail <= 0 {
		tail = 50
	}
	if tail > 2000 {
		tail = 2000
	}
	name := ContainerName(proxyID)
	out, err := dockerCmd(10*time.Second, "logs", "--tail", strconv.Itoa(tail), name)
	if err != nil {
		return ""
	}
	return string(out)
}

// ── Net bytes parser ─────────────────────────────────────────────────────

func ParseNetBytes(s string) int64 {
	s = strings.TrimSpace(strings.ToUpper(s))
	suffixes := []struct {
		suffix string
		mult   float64
	}{
		{"TIB", math.Pow(1024, 4)},
		{"TB", math.Pow(1024, 4)},
		{"GIB", math.Pow(1024, 3)},
		{"GB", math.Pow(1024, 3)},
		{"MIB", math.Pow(1024, 2)},
		{"MB", math.Pow(1024, 2)},
		{"KIB", 1024},
		{"KB", 1024},
		{"B", 1},
	}
	for _, entry := range suffixes {
		if strings.HasSuffix(s, entry.suffix) {
			numStr := strings.TrimSpace(s[:len(s)-len(entry.suffix)])
			if val, err := strconv.ParseFloat(numStr, 64); err == nil && val >= 0 {
				return int64(val * entry.mult)
			}
		}
	}
	return 0
}

// ── Background tasks ─────────────────────────────────────────────────────

func TrafficCollector(ctx context.Context, intervalSec int) {
	if intervalSec <= 0 {
		intervalSec = 10
	}
	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			CollectTrafficOnce()
		}
	}
}

// CollectTrafficOnce runs one traffic-collection pass across all enabled proxies.
func CollectTrafficOnce() {
	var proxies []database.Proxy
	database.DB.Where("enabled = ?", true).Preload("Clients").Find(&proxies)

	now := time.Now().Unix()

	for i := range proxies {
		p := &proxies[i]
		backend := GetBackend(p.Backend)

		if um, ok := backend.(UserManager); ok {
			users, err := um.ListUsers(p.Port)
			if err != nil {
				log.Printf("Warning: telemt API unreachable for proxy %d (port %d): %v — falling back to docker stats",
					p.ID, p.Port, err)
				collectDockerStats(p)
				continue
			}

			clients := p.Clients

			var totalDeltaDown, totalDeltaUp int64
			needConfigRefresh := false
			for j := range clients {
				cl := &clients[j]
				for _, u := range users {
					if MatchSecret(cl.Secret, u.Secret) {
						deltaOctets := u.TotalOctets - cl.LastStatOctets
						if deltaOctets < 0 {
							deltaOctets = u.TotalOctets
						}

						half := deltaOctets / 2
						upDelta := deltaOctets - half
						newDown := cl.TrafficDown + half
						newUp := cl.TrafficUp + upDelta

						updates := map[string]interface{}{
							"traffic_down":     newDown,
							"traffic_up":       newUp,
							"last_stat_octets": u.TotalOctets,
						}
						if u.CurrentConnections > 0 || deltaOctets > 0 {
							updates["last_online"] = now
						}
						database.DB.Model(cl).Updates(updates)

						totalDeltaDown += half
						totalDeltaUp += upDelta

						if cl.TrafficLimit > 0 && (newDown+newUp) >= cl.TrafficLimit && cl.Enabled {
							database.DB.Model(cl).Update("enabled", false)
							if err := um.RemoveUser(p.Port, u.Username); err != nil {
								log.Printf("Warning: failed to remove user %s from telemt: %v", u.Username, err)
							}
							log.Printf("Client %s (proxy %d) disabled: traffic limit exceeded (%d/%d)",
								cl.Name, p.ID, newDown+newUp, cl.TrafficLimit)
							needConfigRefresh = true
						}
						break
					}
				}
			}

			// Update config so disabled users stay gone after container restart
			if needConfigRefresh {
				RefreshConfig(p)
			}

			if totalDeltaDown > 0 || totalDeltaUp > 0 {
				newProxyDown := p.TrafficDown + totalDeltaDown
				newProxyUp := p.TrafficUp + totalDeltaUp
				database.DB.Model(p).Updates(map[string]interface{}{
					"traffic_down": newProxyDown,
					"traffic_up":   newProxyUp,
				})

				if p.TrafficLimit > 0 && (newProxyDown+newProxyUp) >= p.TrafficLimit {
					database.DB.Model(p).Updates(map[string]interface{}{
						"enabled": false, "container_id": "",
					})
					StopProxy(p.ID)
					log.Printf("Proxy %d disabled: traffic limit exceeded (%d/%d)",
						p.ID, newProxyDown+newProxyUp, p.TrafficLimit)
				}
			}
		} else {
			collectDockerStats(p)
		}
	}
}

func collectDockerStats(p *database.Proxy) {
	if p.Backend == "official" {
		deltaDown, deltaUp, ok := GetOfficialTrafficDelta(p.ID, p.Port)
		if !ok || (deltaDown == 0 && deltaUp == 0) {
			return
		}
		newDown := p.TrafficDown + deltaDown
		newUp := p.TrafficUp + deltaUp
		database.DB.Model(p).Updates(map[string]interface{}{
			"traffic_down": newDown,
			"traffic_up":   newUp,
		})
		if p.TrafficLimit > 0 && (newDown+newUp) >= p.TrafficLimit && p.Enabled {
			database.DB.Model(p).Updates(map[string]interface{}{
				"enabled": false, "container_id": "",
			})
			StopProxy(p.ID)
			log.Printf("Proxy %d disabled: traffic limit exceeded (%d/%d)",
				p.ID, newDown+newUp, p.TrafficLimit)
		}
		return
	}

	stats := GetContainerStats(p.ID)
	rx := ParseNetBytes(stats.NetRx)
	tx := ParseNetBytes(stats.NetTx)

	deltaRx := rx - p.LastStatDown
	deltaTx := tx - p.LastStatUp
	if deltaRx < 0 {
		deltaRx = rx
	}
	if deltaTx < 0 {
		deltaTx = tx
	}

	if deltaRx > 0 || deltaTx > 0 {
		newDown := p.TrafficDown + deltaRx
		newUp := p.TrafficUp + deltaTx
		database.DB.Model(p).Updates(map[string]interface{}{
			"traffic_down":   newDown,
			"traffic_up":     newUp,
			"last_stat_down": rx,
			"last_stat_up":   tx,
		})

		if p.TrafficLimit > 0 && (newDown+newUp) >= p.TrafficLimit && p.Enabled {
			database.DB.Model(p).Updates(map[string]interface{}{
				"enabled": false, "container_id": "",
			})
			StopProxy(p.ID)
			log.Printf("Proxy %d disabled: traffic limit exceeded (%d/%d)",
				p.ID, newDown+newUp, p.TrafficLimit)
		}
	}
}

// ExtractKey extracts the 32-hex (16-byte) key from a panel secret.
//
// 32 hex chars (16 bytes): "simple" mode — the whole string IS the key.
// >32 hex chars: proper fake-TLS or dd-secure — strip "ee"/"dd" prefix, first 32 hex = key.
func ExtractKey(secret string) string {
	s := strings.ToLower(strings.TrimSpace(secret))
	if len(s) <= 32 {
		for len(s) < 32 {
			s += "0"
		}
		return s
	}
	// Longer secret: ee/dd + 32hex_key (+ optional domain_hex)
	raw := s
	if strings.HasPrefix(raw, "ee") || strings.HasPrefix(raw, "dd") {
		raw = raw[2:]
	}
	if len(raw) > 32 {
		raw = raw[:32]
	}
	for len(raw) < 32 {
		raw += "0"
	}
	return raw
}

// MatchSecret compares a panel secret with a telemt API secret.
// telemt may strip the ee/dd prefix, so we try multiple variants.
func MatchSecret(panelSecret, telemtSecret string) bool {
	if panelSecret == "" || telemtSecret == "" {
		return false
	}
	if strings.EqualFold(panelSecret, telemtSecret) {
		return true
	}
	if strings.EqualFold(ExtractKey(panelSecret), telemtSecret) {
		return true
	}
	// telemt may strip ee/dd prefix even from short (32-char) legacy secrets
	lower := strings.ToLower(panelSecret)
	if len(lower) >= 2 && (strings.HasPrefix(lower, "ee") || strings.HasPrefix(lower, "dd")) {
		if strings.EqualFold(lower[2:], telemtSecret) {
			return true
		}
	}
	return false
}

func ExpiryChecker(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			CheckExpiredOnce()
		}
	}
}

// CheckExpiredOnce disables expired clients and syncs proxy backends.
func CheckExpiredOnce() {
	n, expiredClients := database.DisableExpiredClients()
	if n == 0 {
		return
	}
	log.Printf("Disabled %d expired client(s)", n)

	proxyClients := make(map[uint][]database.Client)
	for _, cl := range expiredClients {
		proxyClients[cl.ProxyID] = append(proxyClients[cl.ProxyID], cl)
	}

	for pid, cls := range proxyClients {
		var p database.Proxy
		if database.DB.First(&p, pid).Error != nil || !p.Enabled {
			continue
		}

		backend := GetBackend(p.Backend)
		if um, ok := backend.(UserManager); ok {
			// Telemt: remove expired users via API
			for _, cl := range cls {
				if err := um.RemoveUser(p.Port, fmt.Sprintf("user_%d", cl.ID)); err != nil {
					log.Printf("Warning: failed to remove expired user_%d from telemt: %v", cl.ID, err)
				}
			}
			// Update config file for future container restarts
			RefreshConfig(&p)
		} else {
			// Official: restart container with remaining secrets
			dbClients := database.GetEnabledClients(p.ID)
			entries := ClientEntriesFromDB(dbClients)
			if len(entries) > 0 {
				cid, err := StartProxy(p.ID, p.Port, entries, p.FakeTLSDomain, p.Backend, p.AdTag)
				if err != nil {
					log.Printf("Warning: failed to restart proxy %d after client expiry: %v", p.ID, err)
				} else {
					database.DB.Model(&p).Update("container_id", cid)
				}
			} else {
				StopProxy(p.ID)
				database.DB.Model(&p).Updates(map[string]interface{}{
					"enabled": false, "container_id": "",
				})
			}
		}
	}
}
