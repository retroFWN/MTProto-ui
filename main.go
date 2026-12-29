package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"mtproxy-panel/botmanager"
	"mtproxy-panel/config"
	"mtproxy-panel/database"
	"mtproxy-panel/proxy"
	"mtproxy-panel/web"
)

func newHTTPServer(addr string, handler http.Handler, tlsCfg *tls.Config) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

func sanitizeRedirectHost(hostHeader, fallbackDomain string) string {
	if fallbackDomain != "" {
		return fallbackDomain
	}
	h := strings.TrimSpace(hostHeader)
	if hostOnly, _, err := net.SplitHostPort(h); err == nil {
		h = hostOnly
	}
	if h == "" || strings.ContainsAny(h, "/\\ \r\n\t@") {
		return ""
	}
	return h
}

func autoStartBotIfEnabled(ctx context.Context, cfg *config.Config) {
	if database.GetSetting("tg_bot_enabled") != "true" {
		return
	}
	token := strings.TrimSpace(database.GetSetting("tg_bot_token"))
	if token == "" {
		return
	}
	adminIDs := strings.TrimSpace(database.GetSetting("tg_admin_ids"))
	panelURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	botDir := filepath.Join(cfg.BaseDir, "bot")

	// Small delay so the HTTP listener is ready before the bot calls the API.
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}

	if err := botmanager.Start(botDir, token, adminIDs, panelURL, cfg.SecretKey); err != nil {
		log.Printf("Warning: failed to auto-start Telegram bot: %v", err)
	}
}

func main() {
	testMode := flag.Bool("test", false, "spin up C + Rust proxies on test ports, print tg:// links, wait for Ctrl+C")
	testIP := flag.String("test-ip", "", "server IP for test tg:// links (auto-detect if empty)")
	testDomain := flag.String("test-domain", "google.com", "fake-TLS domain for test proxies")
	testPortC := flag.Int("test-port-c", 10443, "port for C proxy in test mode")
	testPortRust := flag.Int("test-port-rust", 10444, "port for Rust proxy in test mode")
	flag.Parse()

	if *testMode {
		// Minimal init — just need proxy backends + DataHostPath
		cfg := config.Load()
		proxy.ContainerPfx = cfg.ContainerPfx
		proxy.DockerHostIP = cfg.DockerHostIP
		proxy.DataHostPath = cfg.DataHostPath
		proxy.DataDir = cfg.DataDir

		ip := *testIP
		if ip == "" {
			ip = os.Getenv("TEST_SERVER_IP")
		}
		if ip == "" {
			ip = "YOUR_SERVER_IP"
		}

		proxy.RunTestMode(proxy.TestConfig{
			ServerIP:     ip,
			Domain:       *testDomain,
			PortOfficial: *testPortC,
			PortTelemt:   *testPortRust,
		})
		return
	}

	cfg := config.Load()

	database.Init(cfg.DBPath)
	database.Seed(cfg.DefaultUser, cfg.DefaultPass)
	proxy.ContainerPfx = cfg.ContainerPfx
	proxy.DockerHostIP = cfg.DockerHostIP
	proxy.DataHostPath = cfg.DataHostPath
	proxy.DataDir = cfg.DataDir

	bgCtx, bgCancel := context.WithCancel(context.Background())

	// Background tasks
	go proxy.TrafficCollector(bgCtx, cfg.StatsInterval)
	go proxy.ExpiryChecker(bgCtx)

	// Check domain: env var first, then DB setting
	domain := cfg.Domain
	if domain == "" {
		domain = strings.TrimSpace(database.GetSetting("panel_domain"))
	}
	cfg.Domain = domain

	router := web.NewRouter(cfg)

	// Check for valid custom SSL certificate (both cert and key must exist and load cleanly)
	customCert := filepath.Join(cfg.DataDir, "custom-certs", "cert.pem")
	customKey := filepath.Join(cfg.DataDir, "custom-certs", "key.pem")
	hasCustomCert := false
	if _, err1 := os.Stat(customCert); err1 == nil {
		if _, err2 := os.Stat(customKey); err2 == nil {
			if _, err3 := tls.LoadX509KeyPair(customCert, customKey); err3 == nil {
				hasCustomCert = true
			} else {
				log.Printf("Warning: custom SSL cert/key invalid (%v); falling back", err3)
			}
		} else {
			log.Printf("Warning: custom cert found without matching key.pem; falling back")
		}
	}

	var servers []*http.Server
	errCh := make(chan error, 3)

	if hasCustomCert {
		// HTTP :80 — redirect to HTTPS
		redirectSrv := newHTTPServer(":80", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := sanitizeRedirectHost(r.Host, cfg.Domain)
			if host == "" {
				http.Error(w, "Invalid Host header", http.StatusBadRequest)
				return
			}
			target := "https://" + host + r.URL.RequestURI()
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		}), nil)
		servers = append(servers, redirectSrv)
		go func() {
			log.Printf("HTTP :80 → HTTPS redirect")
			if err := redirectSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("HTTP listener error: %v", err)
			}
		}()

		// Internal HTTP API for bot/internal access
		internalAddr := fmt.Sprintf("127.0.0.1:%d", cfg.Port)
		internalSrv := newHTTPServer(internalAddr, router.Handler(), nil)
		servers = append(servers, internalSrv)
		go func() {
			log.Printf("Internal API on http://%s", internalAddr)
			if err := internalSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("Internal HTTP listener error: %v", err)
			}
		}()

		httpsSrv := newHTTPServer(":443", router.Handler(), &tls.Config{
			MinVersion: tls.VersionTLS12,
		})
		servers = append(servers, httpsSrv)

		log.Printf("MTProxy Panel starting on https://:443 (custom certificate)")
		log.Printf("Default username: %s", cfg.DefaultUser)
		go autoStartBotIfEnabled(bgCtx, cfg)

		go func() {
			if err := httpsSrv.ListenAndServeTLS(customCert, customKey); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("HTTPS server failed: %w", err)
			}
		}()
	} else if domain != "" {
		// Auto-SSL via Let's Encrypt
		certDir := filepath.Join(cfg.DataDir, "certs")
		manager := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(domain),
			Cache:      autocert.DirCache(certDir),
		}

		// HTTP :80 — ACME challenges + redirect to HTTPS
		acmeSrv := newHTTPServer(":80", manager.HTTPHandler(nil), nil)
		servers = append(servers, acmeSrv)
		go func() {
			log.Printf("HTTP → https://%s (redirect + ACME)", domain)
			if err := acmeSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("HTTP listener error: %v", err)
			}
		}()

		// Internal HTTP API for bot/internal access
		internalAddr := fmt.Sprintf("127.0.0.1:%d", cfg.Port)
		internalSrv := newHTTPServer(internalAddr, router.Handler(), nil)
		servers = append(servers, internalSrv)
		go func() {
			log.Printf("Internal API on http://%s", internalAddr)
			if err := internalSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("Internal HTTP listener error: %v", err)
			}
		}()

		httpsSrv := newHTTPServer(":443", router.Handler(), &tls.Config{
			GetCertificate: manager.GetCertificate,
			MinVersion:     tls.VersionTLS12,
		})
		servers = append(servers, httpsSrv)

		log.Printf("MTProxy Panel starting on https://%s", domain)
		log.Printf("Default username: %s", cfg.DefaultUser)
		go autoStartBotIfEnabled(bgCtx, cfg)

		go func() {
			if err := httpsSrv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("HTTPS server failed: %w", err)
			}
		}()
	} else {
		// Plain HTTP
		addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
		httpSrv := newHTTPServer(addr, router.Handler(), nil)
		servers = append(servers, httpSrv)

		log.Printf("MTProxy Panel starting on http://%s", addr)
		log.Printf("Default username: %s", cfg.DefaultUser)
		log.Printf("Tip: set PANEL_DOMAIN or panel_domain in settings to enable auto-SSL")
		go autoStartBotIfEnabled(bgCtx, cfg)

		go func() {
			if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("HTTP server failed: %w", err)
			}
		}()
	}

	// Wait for signal or fatal server error
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	exitCode := 0
	select {
	case err := <-errCh:
		log.Printf("Fatal: %v", err)
		exitCode = 1
	case sig := <-sigCh:
		log.Printf("Received signal %s, shutting down gracefully...", sig)
	}

	bgCancel()
	proxy.Shutdown()
	_ = botmanager.Stop()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	for _, srv := range servers {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("Server shutdown warning (%s): %v", srv.Addr, err)
		}
	}

	if err := database.Close(); err != nil {
		log.Printf("Database close warning: %v", err)
	}
	log.Printf("Shutdown complete")
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
