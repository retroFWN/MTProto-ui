package proxy

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OfficialBackend wraps the official telegrammessenger/proxy (C).
type OfficialBackend struct{}

func (b *OfficialBackend) Info() BackendInfo {
	return BackendInfo{
		ID:          "official",
		Name:        "Official MTProto Proxy",
		Lang:        "C",
		Image:       "telegrammessenger/proxy",
		Description: "be_official_desc",
		Features: []Feature{
			{"be_feat_basic_proxy", true},
			{"be_feat_fake_tls", false},
			{"be_feat_multi_secret", true},
			{"be_feat_auto_config", true},
			{"be_feat_per_user_stats", false},
			{"be_feat_prometheus", false},
			{"be_feat_management_api", false},
			{"be_feat_dynamic_secrets", false},
			{"be_feat_device_limit", false},
			{"be_feat_anti_replay", false},
		},
	}
}

// OfficialStatsPort returns the loopback HTTP stats port for an official C proxy.
func OfficialStatsPort(proxyPort int) int {
	if proxyPort <= 45535 {
		return proxyPort + 20000
	}
	return proxyPort - 20000
}

func (b *OfficialBackend) BuildRunArgs(containerName string, port int, clients []ClientEntry, domain string, adTag string) []string {
	if len(clients) == 0 {
		return nil
	}

	statsPort := OfficialStatsPort(port)

	// Build -S flags for all clients (keys are already validated 32-hex lowercase).
	var secretFlags strings.Builder
	for _, cl := range clients {
		secretFlags.WriteString(" -S ")
		secretFlags.WriteString(ExtractKey(cl.Secret))
	}
	tagFlag := ""
	if adTag != "" {
		tagFlag = " -P " + strings.ToLower(strings.TrimSpace(adTag))
	}

	// Use --network host so source ports are not rewritten by bridge NAT
	// (Telegram's middle-proxy RPC KDF binds to the client source port).
	// Single-process epoll mode (no -M) keeps accurate per-proxy tcp_readv/writev
	// byte counters in --http-stats (multi-worker mode only reports master /stats I/O).
	script := fmt.Sprintf(`set -e
curl -fsS --max-time 10 https://core.telegram.org/getProxyConfig -o /etc/telegram/backend.conf
curl -fsS --max-time 10 https://core.telegram.org/getProxySecret -o /etc/telegram/proxy-secret || cp /etc/telegram/hello-explorers-how-are-you-doing /etc/telegram/proxy-secret
INTERNAL_IP="$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") print $(i+1)}' | head -n1)"
EXTERNAL_IP="$(curl -fsS -4 --max-time 5 https://ifconfig.me/ip 2>/dev/null || curl -fsS -4 --max-time 5 https://digitalresistance.dog/myIp 2>/dev/null || true)"
NAT_ARGS=""
if [ -n "$INTERNAL_IP" ] && [ -n "$EXTERNAL_IP" ] && [ "$INTERNAL_IP" != "$EXTERNAL_IP" ]; then
  NAT_ARGS="--nat-info ${INTERNAL_IP}:${EXTERNAL_IP}"
fi
echo "[+] Starting official mtproto-proxy on :%d (stats 127.0.0.1:%d, nat=${INTERNAL_IP:-none}->${EXTERNAL_IP:-none})"
exec /usr/local/bin/mtproto-proxy --http-stats -p %d -H %d -C 60000 --aes-pwd /etc/telegram/proxy-secret -u root /etc/telegram/backend.conf --allow-skip-dh $NAT_ARGS%s%s`,
		port, statsPort, statsPort, port, secretFlags.String(), tagFlag)

	return []string{
		"run", "-d",
		"--name", containerName,
		"--restart", "unless-stopped",
		"--network", "host",
		"--entrypoint", "/bin/bash",
		"telegrammessenger/proxy",
		"-c", script,
	}
}

func (b *OfficialBackend) PullImage() error {
	out, err := dockerCmd(10*time.Minute, "pull", "telegrammessenger/proxy")
	if err != nil {
		return fmt.Errorf("docker pull failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// officialStatsSnapshot holds counters parsed from mtproto-proxy's /stats endpoint.
type officialStatsSnapshot struct {
	ReadBytes     int64
	WriteBytes    int64
	ForwardedMsgs int64 // tot_forwarded_queries + tot_forwarded_responses
	RespBytes     int64 // HTTP response size of this /stats poll (overhead to subtract next tick)
}

var (
	officialPrevMu sync.Mutex
	officialPrev   = map[uint]officialStatsSnapshot{}
)

// ClearOfficialStats removes cached /stats baseline for a stopped or deleted proxy.
func ClearOfficialStats(proxyID uint) {
	officialPrevMu.Lock()
	delete(officialPrev, proxyID)
	officialPrevMu.Unlock()
}

// ClearAllOfficialStats clears all cached /stats baselines.
func ClearAllOfficialStats() {
	officialPrevMu.Lock()
	clear(officialPrev)
	officialPrevMu.Unlock()
}

// parseOfficialStats extracts byte and forwarded-message counters from /stats output.
func parseOfficialStats(body string) (officialStatsSnapshot, bool) {
	var snap officialStatsSnapshot
	var gotRx, gotTx bool
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || v < 0 {
			continue
		}
		switch fields[0] {
		case "tcp_readv_bytes":
			snap.ReadBytes = v
			gotRx = true
		case "tcp_writev_bytes":
			snap.WriteBytes = v
			gotTx = true
		case "tot_forwarded_queries", "tot_forwarded_responses":
			snap.ForwardedMsgs += v
		}
	}
	snap.RespBytes = int64(len(body)) + 128 // body + HTTP status/headers overhead
	return snap, gotRx || gotTx
}

// GetOfficialTrafficDelta reads mtproto-proxy's /stats and returns only real
// forwarded client traffic delta (excluding idle /stats polling and DC keepalives).
func GetOfficialTrafficDelta(proxyID uint, proxyPort int) (deltaDown int64, deltaUp int64, ok bool) {
	snap, parsed := fetchOfficialStats(proxyID, proxyPort)
	if !parsed {
		return 0, 0, false
	}

	officialPrevMu.Lock()
	prev, hasPrev := officialPrev[proxyID]
	officialPrev[proxyID] = snap
	officialPrevMu.Unlock()

	if !hasPrev {
		// First sample after startup/panel restart: establish baseline only.
		return 0, 0, true
	}

	// Container restarted if counters wrapped backwards.
	if snap.ForwardedMsgs < prev.ForwardedMsgs || snap.ReadBytes < prev.ReadBytes || snap.WriteBytes < prev.WriteBytes {
		return 0, 0, true
	}

	// If no client messages were forwarded since the previous tick, ignore /stats & DC keepalive overhead.
	if snap.ForwardedMsgs == prev.ForwardedMsgs {
		return 0, 0, true
	}

	// Subtract the /stats HTTP request/response overhead from this tick.
	const statsReqOverhead = 128
	rawRx := snap.ReadBytes - prev.ReadBytes - statsReqOverhead
	rawTx := snap.WriteBytes - prev.WriteBytes - prev.RespBytes
	if rawRx < 0 {
		rawRx = 0
	}
	if rawTx < 0 {
		rawTx = 0
	}

	// Each proxied client byte traverses both readv (in) and writev (out), so divide by 2
	// to report actual client-side transfer (matching telemt's total_octets semantics).
	total := (rawRx + rawTx) / 2
	deltaDown = total / 2
	deltaUp = total - deltaDown
	return deltaDown, deltaUp, true
}

func fetchOfficialStats(proxyID uint, proxyPort int) (officialStatsSnapshot, bool) {
	statsPort := OfficialStatsPort(proxyPort)
	url := fmt.Sprintf("http://%s:%d/stats", DockerHostIP, statsPort)
	resp, err := httpClient.Get(url)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10)); err == nil {
				if snap, parsed := parseOfficialStats(string(body)); parsed {
					return snap, true
				}
			}
		} else {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		}
	}

	// Fallback for bridge-networked panel container: query container loopback via docker exec.
	name := ContainerName(proxyID)
	cmd := fmt.Sprintf(`exec 3<>/dev/tcp/127.0.0.1/%d && printf "GET /stats HTTP/1.0\r\nHost: localhost\r\n\r\n" >&3 && cat <&3`, statsPort)
	out, err := dockerOutput(5*time.Second, "exec", name, "bash", "-c", cmd)
	if err != nil {
		return officialStatsSnapshot{}, false
	}
	return parseOfficialStats(string(out))
}
