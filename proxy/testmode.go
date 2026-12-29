package proxy

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// TestConfig holds settings for the quick test mode.
type TestConfig struct {
	ServerIP     string // external IP for tg:// links
	Domain       string // fake-TLS domain (default: google.com)
	PortOfficial int    // port for C proxy (default: 10443)
	PortTelemt   int    // port for telemt Rust proxy (default: 10444)
}

// RunTestMode spins up one Official (C) and one Telemt (Rust) proxy container,
// prints tg:// links for both, and waits for Ctrl+C to tear them down.
func RunTestMode(tc TestConfig) {
	if tc.Domain == "" {
		tc.Domain = "google.com"
	}
	if tc.PortOfficial == 0 {
		tc.PortOfficial = 10443
	}
	if tc.PortTelemt == 0 {
		tc.PortTelemt = 10444
	}
	if tc.ServerIP == "" {
		tc.ServerIP = "YOUR_SERVER_IP"
	}

	type testProxy struct {
		label   string
		backend string
		port    int
		name    string
		secret  string
	}

	proxies := []testProxy{
		{"C (official)", "official", tc.PortOfficial, "mtproxy-test-official", GenerateSecretForBackend("official", tc.Domain)},
		{"Rust (telemt)", "telemt", tc.PortTelemt, "mtproxy-test-telemt", GenerateSecretForBackend("telemt", tc.Domain)},
	}

	fmt.Println("=== MTProxy Test Mode ===")
	fmt.Printf("Domain : %s\n", tc.Domain)
	fmt.Println()

	var started []testProxy

	// Pull/build missing images before starting
	imageReady := make(map[string]bool)
	for _, p := range proxies {
		backend := GetBackend(p.backend)
		img := backend.Info().Image
		if out, _ := dockerOutput(10*time.Second, "images", "-q", img); len(strings.TrimSpace(string(out))) == 0 {
			log.Printf("Image %s not found, building/pulling...", img)
			if err := backend.PullImage(); err != nil {
				log.Printf("Failed to get image %s: %v", img, err)
				continue
			}
		}
		imageReady[p.backend] = true
	}

	for _, p := range proxies {
		if !imageReady[p.backend] {
			log.Printf("[%s] image not available, skipping", p.label)
			continue
		}
		backend := GetBackend(p.backend)
		if backend == nil {
			log.Printf("[%s] backend not found, skipping", p.label)
			continue
		}

		// Stop leftover container from previous test run
		_, _ = dockerCmd(10*time.Second, "stop", "-t", "2", p.name)
		_, _ = dockerCmd(10*time.Second, "rm", "-f", p.name)

		args := backend.BuildRunArgs(p.name, p.port, []ClientEntry{{ID: 0, Secret: p.secret}}, tc.Domain, "")
		log.Printf("[%s] docker %s", p.label, maskSecretArgs(args))

		out, err := dockerCmd(30*time.Second, args...)
		if err != nil {
			log.Printf("[%s] FAILED: %v\n%s", p.label, err, string(out))
			continue
		}

		cid := strings.TrimSpace(string(out))
		if len(cid) > 12 {
			cid = cid[:12]
		}
		log.Printf("[%s] container %s started (ID: %s)", p.label, p.name, cid)

		// Health check — wait and verify container is still alive
		time.Sleep(3 * time.Second)
		inspect, _ := dockerOutput(5*time.Second, "inspect", "--format", "{{.State.Running}}", p.name)
		if strings.TrimSpace(string(inspect)) != "true" {
			log.Printf("[%s] CRASHED — container logs:", p.label)
			logs, _ := dockerCmd(10*time.Second, "logs", p.name)
			fmt.Println(string(logs))
			_, _ = dockerCmd(10*time.Second, "rm", "-f", p.name)
			continue
		}

		started = append(started, p)
		link := BuildTgLink(tc.ServerIP, p.port, p.secret, p.backend, tc.Domain)
		fmt.Printf("\n  %s  port %d\n  Secret: %s\n  %s\n", p.label, p.port, p.secret, link)
	}

	if len(started) == 0 {
		fmt.Println("\nNo proxies started. Check Docker and images (docker images | grep -E 'telegrammessenger|telemt').")
		os.Exit(1)
	}

	fmt.Printf("\n%d/%d proxies running. Press Ctrl+C to stop and clean up.\n\n", len(started), len(proxies))

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	fmt.Println("\n=== Container logs ===")
	for _, p := range started {
		fmt.Printf("\n--- %s (%s) ---\n", p.label, p.name)
		logs, _ := dockerCmd(10*time.Second, "logs", "--tail", "30", p.name)
		fmt.Println(string(logs))
	}

	fmt.Println("Stopping test containers...")
	for _, p := range started {
		_, _ = dockerCmd(10*time.Second, "stop", "-t", "2", p.name)
		_, _ = dockerCmd(10*time.Second, "rm", "-f", p.name)
		if p.backend == "telemt" {
			_ = os.RemoveAll(telemtConfigDir(p.name))
		}
		log.Printf("[%s] stopped", p.label)
	}
	fmt.Println("Done.")
}
