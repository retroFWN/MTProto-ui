package proxy

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// Feature describes a single capability of a proxy backend.
type Feature struct {
	Name      string `json:"name"`
	Supported bool   `json:"supported"`
}

// BackendInfo holds metadata about a proxy backend for UI display.
type BackendInfo struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Lang        string    `json:"lang"`
	Image       string    `json:"image"`
	Description string    `json:"description"`
	Features    []Feature `json:"features"`
}

// Backend is the interface every proxy engine must implement.
type Backend interface {
	Info() BackendInfo
	BuildRunArgs(containerName string, port int, clients []ClientEntry, domain string, adTag string) []string
	PullImage() error
}

// UserManager is an optional interface for backends that support per-user management via API.
type UserManager interface {
	// AddUser creates a user on the running proxy. Returns error if proxy not reachable.
	AddUser(proxyPort int, username, secret string, maxConns int, quotaBytes int64, expiryUnix int64) error
	// RemoveUser deletes a user from the running proxy.
	RemoveUser(proxyPort int, username string) error
	// ListUsers returns live per-user stats from the running proxy.
	ListUsers(proxyPort int) ([]UserStats, error)
	// GetSummary returns overall proxy stats.
	GetSummary(proxyPort int) (*ProxySummary, error)
}

// UserStats holds live per-user data from telemt API.
type UserStats struct {
	Username           string   `json:"username"`
	Secret             string   `json:"secret"`
	CurrentConnections int      `json:"current_connections"`
	TotalOctets        int64    `json:"total_octets"`
	ActiveUniqueIPs    int      `json:"active_unique_ips"`
	ActiveIPList       []string `json:"active_unique_ips_list"`
}

// ProxySummary holds overall proxy stats.
type ProxySummary struct {
	UptimeSeconds      int   `json:"uptime_seconds"`
	ConnectionsTotal   int64 `json:"connections_total"`
	ConfiguredUsers    int   `json:"configured_users"`
	CurrentConnections int64 `json:"current_connections"`
}

// ClientEntry carries per-client data needed by backends (config + API sync).
type ClientEntry struct {
	ID           uint
	Secret       string
	TrafficLimit int64
	ExpiryTime   int64
}

// ── Validation ──────────────────────────────────────────────────────────

var (
	domainRegex = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	adTagRegex  = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
)

// ValidateDomain checks that a Fake-TLS / panel domain is a safe hostname.
func ValidateDomain(domain string) error {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return fmt.Errorf("domain cannot be empty")
	}
	if len(domain) > 253 {
		return fmt.Errorf("domain is too long (max 253 chars)")
	}
	if !domainRegex.MatchString(domain) {
		return fmt.Errorf("invalid domain name")
	}
	return nil
}

// ValidateAdTag checks that an AD tag is either empty or 32 hex characters.
func ValidateAdTag(adTag string) error {
	adTag = strings.TrimSpace(adTag)
	if adTag == "" {
		return nil
	}
	if !adTagRegex.MatchString(adTag) {
		return fmt.Errorf("AD tag must be 32 hexadecimal characters")
	}
	return nil
}

// ValidatePort checks that port is valid for the given backend.
func ValidatePort(port int, backend string) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	if backend == "telemt" && port > 45535 {
		return fmt.Errorf("telemt proxy port must be <= 45535 (metrics port uses port + 20000)")
	}
	return nil
}

// ValidateServerHost checks that server_ip setting is a valid IP address or hostname.
func ValidateServerHost(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil
	}
	if net.ParseIP(host) != nil {
		return nil
	}
	return ValidateDomain(host)
}

// ── Registry ────────────────────────────────────────────────────────────

var backends = map[string]Backend{}

func RegisterBackend(b Backend) {
	backends[b.Info().ID] = b
}

func IsValidBackend(id string) bool {
	_, ok := backends[id]
	return ok
}

func GetBackend(id string) Backend {
	if b, ok := backends[id]; ok {
		return b
	}
	return backends["official"]
}

func AllBackends() []BackendInfo {
	order := []string{"official", "telemt"}
	result := make([]BackendInfo, 0, len(backends))
	seen := make(map[string]bool, len(order))
	for _, id := range order {
		if b, ok := backends[id]; ok {
			result = append(result, b.Info())
			seen[id] = true
		}
	}
	for id, b := range backends {
		if !seen[id] {
			result = append(result, b.Info())
		}
	}
	return result
}

func init() {
	RegisterBackend(&OfficialBackend{})
	RegisterBackend(&TelemtBackend{})
}
