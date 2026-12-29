package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var httpClient = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
	},
}

var DockerHostIP = "127.0.0.1"

// telemtBaseURLFunc can be overridden in tests.
var telemtBaseURLFunc = func(apiPort int) string {
	return fmt.Sprintf("http://%s:%d", DockerHostIP, apiPort)
}

func telemtBaseURL(apiPort int) string {
	return telemtBaseURLFunc(apiPort)
}

// ── List users ──────────────────────────────────────────────────────────

type telemtUsersResponse struct {
	OK   bool `json:"ok"`
	Data []struct {
		Username           string   `json:"username"`
		Secret             string   `json:"secret"`
		CurrentConnections int      `json:"current_connections"`
		TotalOctets        int64    `json:"total_octets"`
		ActiveUniqueIPs    int      `json:"active_unique_ips"`
		ActiveIPList       []string `json:"active_unique_ips_list"`
		Links              struct {
			Classic []string `json:"classic"`
		} `json:"links"`
	} `json:"data"`
}

// extractSecretFromLink parses "secret" query param from a tg://proxy link.
func extractSecretFromLink(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return u.Query().Get("secret")
}

func telemtListUsers(apiPort int) ([]UserStats, error) {
	resp, err := httpClient.Get(telemtBaseURL(apiPort) + "/v1/users")
	if err != nil {
		return nil, fmt.Errorf("telemt API unreachable: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("telemt API read error: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("telemt API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var result telemtUsersResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("telemt API parse error: %w", err)
	}
	if !result.OK {
		return nil, fmt.Errorf("telemt API returned ok=false")
	}

	users := make([]UserStats, 0, len(result.Data))
	for _, u := range result.Data {
		secret := u.Secret
		// telemt doesn't return "secret" field — extract from classic link
		if secret == "" && len(u.Links.Classic) > 0 {
			secret = extractSecretFromLink(u.Links.Classic[0])
		}
		users = append(users, UserStats{
			Username:           u.Username,
			Secret:             secret,
			CurrentConnections: u.CurrentConnections,
			TotalOctets:        u.TotalOctets,
			ActiveUniqueIPs:    u.ActiveUniqueIPs,
			ActiveIPList:       u.ActiveIPList,
		})
	}
	return users, nil
}

// ── Add user ────────────────────────────────────────────────────────────

type telemtCreateUserRequest struct {
	Username      string `json:"username"`
	Secret        string `json:"secret,omitempty"`
	MaxTCPConns   int    `json:"max_tcp_conns,omitempty"`
	DataQuota     int64  `json:"data_quota_bytes,omitempty"`
	ExpirationRFC string `json:"expiration_rfc3339,omitempty"`
}

func telemtAddUser(apiPort int, username, secret string, maxConns int, quotaBytes int64, expiryUnix int64) error {
	req := telemtCreateUserRequest{
		Username: username,
		Secret:   ExtractKey(secret),
	}

	if maxConns > 0 {
		req.MaxTCPConns = maxConns
	}
	if quotaBytes > 0 {
		req.DataQuota = quotaBytes
	}
	if expiryUnix > 0 {
		req.ExpirationRFC = time.Unix(expiryUnix, 0).UTC().Format(time.RFC3339)
	}

	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("telemt marshal request failed: %w", err)
	}
	resp, err := httpClient.Post(
		telemtBaseURL(apiPort)+"/v1/users",
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		return fmt.Errorf("telemt API unreachable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusConflict {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		log.Printf("telemt add user %s: already exists (409)", username)
		return nil
	}
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("telemt add user failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}

// ── Remove user ─────────────────────────────────────────────────────────

func telemtRemoveUser(apiPort int, username string) error {
	req, err := http.NewRequest(
		http.MethodDelete,
		telemtBaseURL(apiPort)+"/v1/users/"+url.PathEscape(username),
		nil,
	)
	if err != nil {
		return fmt.Errorf("telemt build request failed: %w", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("telemt API unreachable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil // already gone
	}
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("telemt remove user failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}

// ── Summary stats ───────────────────────────────────────────────────────

type telemtSummaryResponse struct {
	OK   bool `json:"ok"`
	Data struct {
		UptimeSeconds    float64 `json:"uptime_seconds"`
		ConnectionsTotal int64   `json:"connections_total"`
		ConfiguredUsers  int     `json:"configured_users"`
	} `json:"data"`
}

type telemtConnectionsTotals struct {
	CurrentConnections int64 `json:"current_connections"`
	ActiveUsers        int   `json:"active_users"`
}

type telemtConnectionsResponse struct {
	OK   bool `json:"ok"`
	Data struct {
		// Current telemt format: data.data.totals
		Data *struct {
			Totals telemtConnectionsTotals `json:"totals"`
		} `json:"data"`
		// Legacy telemt format: data.totals
		Totals *telemtConnectionsTotals `json:"totals"`
	} `json:"data"`
}

func telemtGetSummary(apiPort int) (*ProxySummary, error) {
	// Get summary
	resp, err := httpClient.Get(telemtBaseURL(apiPort) + "/v1/stats/summary")
	if err != nil {
		return nil, fmt.Errorf("telemt API unreachable: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("telemt summary read error: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("telemt summary error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var summary telemtSummaryResponse
	if err := json.Unmarshal(body, &summary); err != nil {
		return nil, err
	}
	if !summary.OK {
		return nil, fmt.Errorf("telemt summary returned ok=false")
	}

	result := &ProxySummary{
		UptimeSeconds:    int(summary.Data.UptimeSeconds),
		ConnectionsTotal: summary.Data.ConnectionsTotal,
		ConfiguredUsers:  summary.Data.ConfiguredUsers,
	}

	// Get live connections (best-effort)
	resp2, err := httpClient.Get(telemtBaseURL(apiPort) + "/v1/runtime/connections/summary")
	if err == nil {
		defer resp2.Body.Close()
		if resp2.StatusCode < 400 {
			body2, readErr := io.ReadAll(io.LimitReader(resp2.Body, 1<<20))
			if readErr == nil {
				var conns telemtConnectionsResponse
				if json.Unmarshal(body2, &conns) == nil && conns.OK {
					if conns.Data.Data != nil {
						result.CurrentConnections = conns.Data.Data.Totals.CurrentConnections
					} else if conns.Data.Totals != nil {
						result.CurrentConnections = conns.Data.Totals.CurrentConnections
					}
				}
			}
		} else {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp2.Body, 4096))
		}
	}

	return result, nil
}
