package web

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"mtproxy-panel/auth"
	"mtproxy-panel/botmanager"
	"mtproxy-panel/config"
	"mtproxy-panel/database"
	"mtproxy-panel/proxy"

	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"gorm.io/gorm"
)

const (
	maxCertFileSize  = 1 << 20 // 1 MiB
	minPasswordLen   = 6
	maxPasswordBytes = 72 // bcrypt limit
)

// ── CPU cache ────────────────────────────────────────────────────────────

var (
	cpuCacheMu   sync.Mutex
	cpuCacheVal  float64
	cpuCacheTime time.Time
)

func getCachedCPU() float64 {
	cpuCacheMu.Lock()
	defer cpuCacheMu.Unlock()
	if !cpuCacheTime.IsZero() && time.Since(cpuCacheTime) < 2*time.Second {
		return cpuCacheVal
	}
	pct, _ := cpu.Percent(200*time.Millisecond, false)
	if len(pct) > 0 {
		cpuCacheVal = pct[0]
	}
	cpuCacheTime = time.Now()
	return cpuCacheVal
}

// ── Health & Pages ───────────────────────────────────────────────────────

func HealthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func LoginPage(c *gin.Context) {
	c.HTML(http.StatusOK, "login.html", nil)
}

func DashboardPage(c *gin.Context) {
	c.HTML(http.StatusOK, "dashboard.html", nil)
}

func ProxiesPage(c *gin.Context) {
	c.HTML(http.StatusOK, "proxies.html", nil)
}

func SettingsPage(c *gin.Context) {
	c.HTML(http.StatusOK, "settings.html", nil)
}

// ── Auth ─────────────────────────────────────────────────────────────────

func Login(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Username string `json:"username" binding:"required"`
			Password string `json:"password" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid request"})
			return
		}

		var user database.User
		if database.DB.Where("username = ?", req.Username).First(&user).Error != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"detail": "Invalid credentials"})
			return
		}
		if !auth.CheckPassword(req.Password, user.PasswordHash) {
			c.JSON(http.StatusUnauthorized, gin.H{"detail": "Invalid credentials"})
			return
		}

		token, err := auth.CreateToken(user.Username, cfg.TokenExpiry)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Token creation failed"})
			return
		}

		secure := isSecureRequest(c, cfg)
		maxAge := cfg.TokenExpiry * 60
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("access_token", token, maxAge, "/", "", secure, true)
		ensureCSRFCookie(c, secure)
		c.JSON(http.StatusOK, gin.H{"success": true, "token": token})
	}
}

func Logout(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		secure := isSecureRequest(c, cfg)
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("access_token", "", -1, "/", "", secure, true)
		c.SetCookie("csrf_token", "", -1, "/", "", secure, false)
		c.JSON(http.StatusOK, gin.H{"success": true})
	}
}

func ChangePassword(c *gin.Context) {
	var req struct {
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid request"})
		return
	}
	if len(req.NewPassword) < minPasswordLen {
		c.JSON(http.StatusBadRequest, gin.H{"detail": fmt.Sprintf("New password must be at least %d characters", minPasswordLen)})
		return
	}
	if len([]byte(req.NewPassword)) > maxPasswordBytes {
		c.JSON(http.StatusBadRequest, gin.H{"detail": fmt.Sprintf("New password must not exceed %d bytes", maxPasswordBytes)})
		return
	}

	user := currentUser(c)
	if user == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"detail": "Not authenticated"})
		return
	}
	if !auth.CheckPassword(req.OldPassword, user.PasswordHash) {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Wrong current password"})
		return
	}

	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid password: " + err.Error()})
		return
	}
	if err := database.DB.Model(user).Update("password_hash", hash).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to update password"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ── System ───────────────────────────────────────────────────────────────

func SystemStatus(c *gin.Context) {
	cpuPct := getCachedCPU()
	cpuCount, _ := cpu.Counts(true)
	memInfo, _ := mem.VirtualMemory()

	diskPath := "/"
	if runtime.GOOS == "windows" {
		diskPath = "C:\\"
	}
	diskInfo, _ := disk.Usage(diskPath)
	netInfo, _ := net.IOCounters(false)
	hostInfo, _ := host.Info()

	var memTotal, memUsed uint64
	var memPercent float64
	if memInfo != nil {
		memTotal = memInfo.Total
		memUsed = memInfo.Used
		memPercent = memInfo.UsedPercent
	}

	var diskTotal, diskUsed uint64
	var diskPercent float64
	if diskInfo != nil {
		diskTotal = diskInfo.Total
		diskUsed = diskInfo.Used
		diskPercent = diskInfo.UsedPercent
	}

	var netSent, netRecv uint64
	if len(netInfo) > 0 {
		netSent = netInfo[0].BytesSent
		netRecv = netInfo[0].BytesRecv
	}

	var uptime uint64
	var hostname string
	if hostInfo != nil {
		uptime = hostInfo.Uptime
		hostname = hostInfo.Hostname
	}

	c.JSON(http.StatusOK, gin.H{
		"cpu_percent":    cpuPct,
		"cpu_count":      cpuCount,
		"memory_total":   memTotal,
		"memory_used":    memUsed,
		"memory_percent": memPercent,
		"disk_total":     diskTotal,
		"disk_used":      diskUsed,
		"disk_percent":   diskPercent,
		"net_sent":       netSent,
		"net_recv":       netRecv,
		"uptime_seconds": uptime,
		"platform":       runtime.GOOS,
		"hostname":       hostname,
	})
}

// ── Proxies ──────────────────────────────────────────────────────────────

func ListProxies(c *gin.Context) {
	var proxies []database.Proxy
	database.DB.Find(&proxies)

	// Batch client counts in one query
	type countResult struct {
		ProxyID uint  `gorm:"column:proxy_id"`
		Count   int64 `gorm:"column:count"`
	}
	var counts []countResult
	database.DB.Model(&database.Client{}).
		Select("proxy_id, count(*) as count").
		Group("proxy_id").
		Find(&counts)
	countMap := make(map[uint]int64, len(counts))
	for _, cc := range counts {
		countMap[cc.ProxyID] = cc.Count
	}

	ids := make([]uint, len(proxies))
	for i, p := range proxies {
		ids[i] = p.ID
	}
	statuses := proxy.GetContainerStatuses(ids)

	result := make([]gin.H, 0, len(proxies))
	for _, p := range proxies {
		status := statuses[p.ID]
		if status.Status == "" {
			status.Status = "stopped"
		}

		result = append(result, gin.H{
			"id":                  p.ID,
			"name":                p.Name,
			"port":                p.Port,
			"fake_tls_domain":     p.FakeTLSDomain,
			"ad_tag":              p.AdTag,
			"backend":             p.Backend,
			"enabled":             p.Enabled,
			"container_id":        p.ContainerID,
			"traffic_up":          p.TrafficUp,
			"traffic_down":        p.TrafficDown,
			"traffic_total_limit": p.TrafficLimit,
			"created_at":          p.CreatedAt,
			"status":              status,
			"client_count":        countMap[p.ID],
		})
	}
	c.JSON(http.StatusOK, result)
}

func CreateProxy(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Name          string `json:"name" binding:"required"`
			Port          int    `json:"port" binding:"required"`
			FakeTLSDomain string `json:"fake_tls_domain"`
			AdTag         string `json:"ad_tag"`
			Backend       string `json:"backend"`
			TrafficLimit  int64  `json:"traffic_total_limit"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
			return
		}

		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Proxy name cannot be empty"})
			return
		}
		req.FakeTLSDomain = strings.TrimSpace(req.FakeTLSDomain)
		if req.FakeTLSDomain == "" {
			req.FakeTLSDomain = "google.com"
		}
		if err := proxy.ValidateDomain(req.FakeTLSDomain); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
			return
		}
		req.AdTag = strings.TrimSpace(req.AdTag)
		if err := proxy.ValidateAdTag(req.AdTag); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
			return
		}
		req.Backend = strings.TrimSpace(req.Backend)
		if req.Backend == "" {
			req.Backend = activeBackend(cfg)
		}
		if !proxy.IsValidBackend(req.Backend) {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Unsupported proxy backend: " + req.Backend})
			return
		}
		if err := proxy.ValidatePort(req.Port, req.Backend); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
			return
		}
		if req.TrafficLimit < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Traffic limit cannot be negative"})
			return
		}

		// Check port uniqueness
		var count int64
		database.DB.Model(&database.Proxy{}).Where("port = ?", req.Port).Count(&count)
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"detail": fmt.Sprintf("Port %d already in use", req.Port)})
			return
		}

		p := database.Proxy{
			Name:          req.Name,
			Port:          req.Port,
			FakeTLSDomain: req.FakeTLSDomain,
			AdTag:         req.AdTag,
			Backend:       req.Backend,
			TrafficLimit:  req.TrafficLimit,
			Enabled:       true,
		}
		secret := proxy.GenerateSecretForBackend(req.Backend, req.FakeTLSDomain)

		err := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
			client := database.Client{
				ProxyID: p.ID,
				Name:    "default",
				Secret:  secret,
				Enabled: true,
			}
			return tx.Create(&client).Error
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to create proxy"})
			return
		}

		// Start proxy container in background to avoid blocking the HTTP response
		go func(proxyID uint, port int, domain, backend, adTag string) {
			dbClients := database.GetEnabledClients(proxyID)
			entries := proxy.ClientEntriesFromDB(dbClients)
			containerID, err := proxy.StartProxy(proxyID, port, entries, domain, backend, adTag)
			if err != nil {
				log.Printf("Failed to start proxy %d: %v", proxyID, err)
				database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("enabled", false)
				return
			}
			database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", containerID)
		}(p.ID, p.Port, p.FakeTLSDomain, p.Backend, p.AdTag)

		c.JSON(http.StatusOK, gin.H{"success": true, "id": p.ID, "secret": secret})
	}
}

func UpdateProxy(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	var req struct {
		Name          *string `json:"name"`
		Port          *int    `json:"port"`
		FakeTLSDomain *string `json:"fake_tls_domain"`
		AdTag         *string `json:"ad_tag"`
		Enabled       *bool   `json:"enabled"`
		TrafficLimit  *int64  `json:"traffic_total_limit"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}

	needRestart := false
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Proxy name cannot be empty"})
			return
		}
		p.Name = name
	}
	if req.Port != nil && *req.Port != p.Port {
		if err := proxy.ValidatePort(*req.Port, p.Backend); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
			return
		}
		var count int64
		database.DB.Model(&database.Proxy{}).Where("port = ? AND id != ?", *req.Port, p.ID).Count(&count)
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"detail": fmt.Sprintf("Port %d already in use", *req.Port)})
			return
		}
		p.Port = *req.Port
		needRestart = true
	}
	if req.FakeTLSDomain != nil {
		domain := strings.TrimSpace(*req.FakeTLSDomain)
		if domain != p.FakeTLSDomain {
			if err := proxy.ValidateDomain(domain); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
				return
			}
			p.FakeTLSDomain = domain
			needRestart = true
		}
	}
	if req.AdTag != nil {
		adTag := strings.TrimSpace(*req.AdTag)
		if adTag != p.AdTag {
			if err := proxy.ValidateAdTag(adTag); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
				return
			}
			p.AdTag = adTag
			needRestart = true
		}
	}
	if req.Enabled != nil && *req.Enabled != p.Enabled {
		p.Enabled = *req.Enabled
		needRestart = true
	}
	if req.TrafficLimit != nil {
		if *req.TrafficLimit < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Traffic limit cannot be negative"})
			return
		}
		p.TrafficLimit = *req.TrafficLimit
	}
	if err := database.DB.Save(&p).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to save proxy"})
		return
	}

	if needRestart {
		if p.Enabled {
			go func(proxyID uint, port int, domain, backend, adTag string) {
				dbClients := database.GetEnabledClients(proxyID)
				entries := proxy.ClientEntriesFromDB(dbClients)
				if len(entries) > 0 {
					cid, err := proxy.RestartProxy(proxyID, port, entries, domain, backend, adTag)
					if err != nil {
						log.Printf("Failed to restart proxy %d: %v", proxyID, err)
						database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Updates(map[string]interface{}{
							"enabled": false, "container_id": "",
						})
						return
					}
					database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
				}
			}(p.ID, p.Port, p.FakeTLSDomain, p.Backend, p.AdTag)
		} else {
			go func(proxyID uint) {
				proxy.StopProxy(proxyID)
				database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Updates(map[string]interface{}{"container_id": ""})
			}(p.ID)
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func DeleteProxy(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	proxy.StopProxy(p.ID)
	proxy.RemoveTelemtConfig(p.ID)
	if err := database.DB.Delete(&p).Error; err != nil { // CASCADE deletes clients (foreign_keys=ON)
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to delete proxy"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func StartProxyHandler(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	dbClients := database.GetEnabledClients(p.ID)
	entries := proxy.ClientEntriesFromDB(dbClients)
	if len(entries) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "No enabled client secrets"})
		return
	}

	database.DB.Model(&p).Update("enabled", true)

	go func(proxyID uint, port int, entries []proxy.ClientEntry, domain, backend, adTag string) {
		cid, err := proxy.StartProxy(proxyID, port, entries, domain, backend, adTag)
		if err != nil {
			log.Printf("Failed to start proxy %d: %v", proxyID, err)
			database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("enabled", false)
			return
		}
		database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
	}(p.ID, p.Port, entries, p.FakeTLSDomain, p.Backend, p.AdTag)

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func StopProxyHandler(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	proxy.StopProxy(p.ID)
	database.DB.Model(&p).Updates(map[string]interface{}{"container_id": "", "enabled": false})
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func RestartProxyHandler(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	dbClients := database.GetEnabledClients(p.ID)
	entries := proxy.ClientEntriesFromDB(dbClients)
	if len(entries) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "No enabled client secrets"})
		return
	}

	database.DB.Model(&p).Update("enabled", true)

	go func(proxyID uint, port int, entries []proxy.ClientEntry, domain, backend, adTag string) {
		cid, err := proxy.RestartProxy(proxyID, port, entries, domain, backend, adTag)
		if err != nil {
			log.Printf("Failed to restart proxy %d: %v", proxyID, err)
			database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Updates(map[string]interface{}{
				"enabled": false, "container_id": "",
			})
			return
		}
		database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
	}(p.ID, p.Port, entries, p.FakeTLSDomain, p.Backend, p.AdTag)

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func ProxyStatsHandler(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}
	c.JSON(http.StatusOK, proxy.GetContainerStats(p.ID))
}

func ProxyLogsHandler(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	tail, err := strconv.Atoi(c.DefaultQuery("tail", "50"))
	if err != nil || tail <= 0 {
		tail = 50
	}
	if tail > 2000 {
		tail = 2000
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"logs": proxy.GetContainerLogs(p.ID, tail)})
}

func ProxyLiveHandler(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, id).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	backend := proxy.GetBackend(p.Backend)
	um, isUserManager := backend.(proxy.UserManager)
	if !isUserManager {
		c.JSON(http.StatusOK, gin.H{"supported": false})
		return
	}

	users, err := um.ListUsers(p.Port)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"supported": true, "error": err.Error()})
		return
	}

	summary, _ := um.GetSummary(p.Port)

	// Match telemt users to panel clients by secret
	var clients []database.Client
	database.DB.Where("proxy_id = ?", p.ID).Find(&clients)

	type liveClient struct {
		ClientID           uint     `json:"client_id"`
		Name               string   `json:"name"`
		CurrentConnections int      `json:"current_connections"`
		TotalOctets        int64    `json:"total_octets"`
		ActiveUniqueIPs    int      `json:"active_unique_ips"`
		ActiveIPList       []string `json:"active_ips"`
	}
	result := make([]liveClient, 0)
	for _, cl := range clients {
		for _, u := range users {
			if proxy.MatchSecret(cl.Secret, u.Secret) {
				result = append(result, liveClient{
					ClientID:           cl.ID,
					Name:               cl.Name,
					CurrentConnections: u.CurrentConnections,
					TotalOctets:        u.TotalOctets,
					ActiveUniqueIPs:    u.ActiveUniqueIPs,
					ActiveIPList:       u.ActiveIPList,
				})
				break
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"supported": true,
		"users":     result,
		"summary":   summary,
	})
}

// ── Clients ──────────────────────────────────────────────────────────────

func ListClients(c *gin.Context) {
	proxyID, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, proxyID).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	serverIP := database.GetServerIP()
	var clients []database.Client
	database.DB.Where("proxy_id = ?", proxyID).Find(&clients)

	result := make([]gin.H, 0, len(clients))
	for _, cl := range clients {
		result = append(result, gin.H{
			"id":            cl.ID,
			"name":          cl.Name,
			"secret":        cl.Secret,
			"enabled":       cl.Enabled,
			"traffic_up":    cl.TrafficUp,
			"traffic_down":  cl.TrafficDown,
			"traffic_limit": cl.TrafficLimit,
			"expiry_time":   cl.ExpiryTime,
			"last_online":   cl.LastOnline,
			"created_at":    cl.CreatedAt,
			"proxy_backend": p.Backend,
			"tg_link":       proxy.BuildTgLink(serverIP, p.Port, cl.Secret, p.Backend, p.FakeTLSDomain),
		})
	}
	c.JSON(http.StatusOK, result)
}

func CreateClient(c *gin.Context) {
	proxyID, ok := parseID(c, "id")
	if !ok {
		return
	}
	var p database.Proxy
	if database.DB.First(&p, proxyID).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Proxy not found"})
		return
	}

	var req struct {
		Name         string `json:"name" binding:"required"`
		TrafficLimit int64  `json:"traffic_limit"`
		ExpiryTime   int64  `json:"expiry_time"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Client name cannot be empty"})
		return
	}
	if req.TrafficLimit < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Traffic limit cannot be negative"})
		return
	}
	if req.ExpiryTime < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Expiry time cannot be negative"})
		return
	}

	secret := proxy.GenerateSecretForBackend(p.Backend, p.FakeTLSDomain)
	cl := database.Client{
		ProxyID:      p.ID,
		Name:         req.Name,
		Secret:       secret,
		Enabled:      true,
		TrafficLimit: req.TrafficLimit,
		ExpiryTime:   req.ExpiryTime,
	}
	if err := database.DB.Create(&cl).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to create client"})
		return
	}

	// Sync to proxy engine
	backend := proxy.GetBackend(p.Backend)
	if um, ok := backend.(proxy.UserManager); ok {
		// Telemt: add via API + update config for future restarts
		username := fmt.Sprintf("user_%d", cl.ID)
		if err := um.AddUser(p.Port, username, secret, 0, req.TrafficLimit, req.ExpiryTime); err != nil {
			log.Printf("Warning: telemt AddUser %s failed: %v", username, err)
		}
		proxy.RefreshConfig(&p)
	} else if p.Enabled {
		// Official: restart container in background to pick up new secret
		go func(proxyID uint, port int, domain, backendName, adTag string) {
			dbClients := database.GetEnabledClients(proxyID)
			entries := proxy.ClientEntriesFromDB(dbClients)
			if len(entries) > 0 {
				cid, err := proxy.RestartProxy(proxyID, port, entries, domain, backendName, adTag)
				if err != nil {
					log.Printf("Warning: failed to restart proxy %d after client creation: %v", proxyID, err)
					return
				}
				database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
			}
		}(p.ID, p.Port, p.FakeTLSDomain, p.Backend, p.AdTag)
	}

	serverIP := database.GetServerIP()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"id":      cl.ID,
		"secret":  secret,
		"tg_link": proxy.BuildTgLink(serverIP, p.Port, secret, p.Backend, p.FakeTLSDomain),
	})
}

func UpdateClient(c *gin.Context) {
	proxyID, ok := parseID(c, "id")
	if !ok {
		return
	}
	clientID, ok := parseID(c, "cid")
	if !ok {
		return
	}

	var cl database.Client
	if database.DB.Where("id = ? AND proxy_id = ?", clientID, proxyID).First(&cl).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Client not found"})
		return
	}

	var req struct {
		Name         *string `json:"name"`
		Enabled      *bool   `json:"enabled"`
		TrafficLimit *int64  `json:"traffic_limit"`
		ExpiryTime   *int64  `json:"expiry_time"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}

	// Track what changed for proxy sync
	enabledChanged := req.Enabled != nil && *req.Enabled != cl.Enabled
	limitsChanged := (req.TrafficLimit != nil && *req.TrafficLimit != cl.TrafficLimit) ||
		(req.ExpiryTime != nil && *req.ExpiryTime != cl.ExpiryTime)

	updates := map[string]interface{}{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Client name cannot be empty"})
			return
		}
		updates["name"] = name
	}
	if req.Enabled != nil {
		updates["enabled"] = *req.Enabled
	}
	if req.TrafficLimit != nil {
		if *req.TrafficLimit < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Traffic limit cannot be negative"})
			return
		}
		updates["traffic_limit"] = *req.TrafficLimit
	}
	if req.ExpiryTime != nil {
		if *req.ExpiryTime < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Expiry time cannot be negative"})
			return
		}
		updates["expiry_time"] = *req.ExpiryTime
	}

	if len(updates) > 0 {
		if err := database.DB.Model(&cl).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to update client"})
			return
		}
	}

	// Sync changes to proxy engine
	if enabledChanged || limitsChanged {
		var p database.Proxy
		if database.DB.First(&p, proxyID).Error == nil && p.Enabled {
			backend := proxy.GetBackend(p.Backend)
			if um, ok := backend.(proxy.UserManager); ok {
				username := fmt.Sprintf("user_%d", cl.ID)
				newEnabled := cl.Enabled
				if req.Enabled != nil {
					newEnabled = *req.Enabled
				}
				if !newEnabled {
					// Disabling client: remove from running proxy
					if err := um.RemoveUser(p.Port, username); err != nil {
						log.Printf("Warning: telemt RemoveUser %s failed: %v", username, err)
					}
				} else {
					// Re-enabling or changing limits: remove + re-add with new params
					newLimit := cl.TrafficLimit
					if req.TrafficLimit != nil {
						newLimit = *req.TrafficLimit
					}
					newExpiry := cl.ExpiryTime
					if req.ExpiryTime != nil {
						newExpiry = *req.ExpiryTime
					}
					if err := um.RemoveUser(p.Port, username); err != nil {
						log.Printf("Warning: telemt RemoveUser %s failed: %v", username, err)
					}
					if err := um.AddUser(p.Port, username, cl.Secret, 0, newLimit, newExpiry); err != nil {
						log.Printf("Warning: telemt AddUser %s failed: %v", username, err)
					} else {
						// telemt resets per-user octet counter upon re-add
						database.DB.Model(&cl).Update("last_stat_octets", 0)
					}
				}
				// Update config for future container restarts
				proxy.RefreshConfig(&p)
			} else if enabledChanged {
				// Official: restart container with updated secret list
				go func(proxyID uint, port int, domain, backendName, adTag string) {
					dbClients := database.GetEnabledClients(proxyID)
					entries := proxy.ClientEntriesFromDB(dbClients)
					if len(entries) > 0 {
						cid, err := proxy.RestartProxy(proxyID, port, entries, domain, backendName, adTag)
						if err != nil {
							log.Printf("Warning: failed to restart proxy %d after client update: %v", proxyID, err)
							return
						}
						database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
					} else {
						proxy.StopProxy(proxyID)
						database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Updates(map[string]interface{}{
							"enabled": false, "container_id": "",
						})
					}
				}(p.ID, p.Port, p.FakeTLSDomain, p.Backend, p.AdTag)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func DeleteClient(c *gin.Context) {
	proxyID, ok := parseID(c, "id")
	if !ok {
		return
	}
	clientID, ok := parseID(c, "cid")
	if !ok {
		return
	}

	var cl database.Client
	if database.DB.Where("id = ? AND proxy_id = ?", clientID, proxyID).First(&cl).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Client not found"})
		return
	}

	// Remove from proxy engine
	var p database.Proxy
	if database.DB.First(&p, proxyID).Error == nil {
		backend := proxy.GetBackend(p.Backend)
		if um, ok := backend.(proxy.UserManager); ok {
			username := fmt.Sprintf("user_%d", clientID)
			if err := um.RemoveUser(p.Port, username); err != nil {
				log.Printf("Warning: telemt RemoveUser %s failed: %v", username, err)
			}
		}
	}

	if err := database.DB.Delete(&cl).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to delete client"})
		return
	}

	// Update proxy state after deletion
	if p.ID > 0 && p.Enabled {
		backend := proxy.GetBackend(p.Backend)
		if _, ok := backend.(proxy.UserManager); ok {
			// Telemt: update config file for future container restarts
			proxy.RefreshConfig(&p)
		} else {
			// Official: restart container without deleted secret
			go func(proxyID uint, port int, domain, backendName, adTag string) {
				dbClients := database.GetEnabledClients(proxyID)
				entries := proxy.ClientEntriesFromDB(dbClients)
				if len(entries) > 0 {
					cid, err := proxy.RestartProxy(proxyID, port, entries, domain, backendName, adTag)
					if err != nil {
						log.Printf("Warning: failed to restart proxy %d after client deletion: %v", proxyID, err)
						return
					}
					database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
				} else {
					proxy.StopProxy(proxyID)
					database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Updates(map[string]interface{}{
						"enabled": false, "container_id": "",
					})
				}
			}(p.ID, p.Port, p.FakeTLSDomain, p.Backend, p.AdTag)
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func ResetClientTraffic(c *gin.Context) {
	proxyID, ok := parseID(c, "id")
	if !ok {
		return
	}
	clientID, ok := parseID(c, "cid")
	if !ok {
		return
	}

	var cl database.Client
	if database.DB.Where("id = ? AND proxy_id = ?", clientID, proxyID).First(&cl).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Client not found"})
		return
	}

	wasDisabled := !cl.Enabled
	if err := database.DB.Model(&cl).Updates(map[string]interface{}{
		"traffic_up":       0,
		"traffic_down":     0,
		"last_stat_octets": 0,
		"enabled":          true,
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to reset traffic"})
		return
	}

	// Sync with proxy engine
	var p database.Proxy
	if database.DB.First(&p, proxyID).Error == nil && p.Enabled {
		backend := proxy.GetBackend(p.Backend)
		if um, ok := backend.(proxy.UserManager); ok {
			username := fmt.Sprintf("user_%d", cl.ID)
			// Always remove+add to reset telemt-side quota counter
			if err := um.RemoveUser(p.Port, username); err != nil {
				log.Printf("Warning: telemt RemoveUser %s failed during reset: %v", username, err)
			}
			if err := um.AddUser(p.Port, username, cl.Secret, 0, cl.TrafficLimit, cl.ExpiryTime); err != nil {
				log.Printf("Warning: telemt AddUser %s failed during reset: %v", username, err)
			}
			if wasDisabled {
				proxy.RefreshConfig(&p)
			}
		} else if wasDisabled {
			// Official: restart to re-add the secret
			go func(proxyID uint, port int, domain, backendName, adTag string) {
				dbClients := database.GetEnabledClients(proxyID)
				entries := proxy.ClientEntriesFromDB(dbClients)
				if len(entries) > 0 {
					cid, err := proxy.RestartProxy(proxyID, port, entries, domain, backendName, adTag)
					if err != nil {
						log.Printf("Warning: failed to restart proxy %d after traffic reset: %v", proxyID, err)
						return
					}
					database.DB.Model(&database.Proxy{}).Where("id = ?", proxyID).Update("container_id", cid)
				}
			}(p.ID, p.Port, p.FakeTLSDomain, p.Backend, p.AdTag)
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ── Settings ─────────────────────────────────────────────────────────────

func GetSettings(c *gin.Context) {
	var settings []database.Setting
	database.DB.Find(&settings)

	result := make(map[string]string, len(settings))
	for _, s := range settings {
		result[s.Key] = s.Value
	}
	c.JSON(http.StatusOK, result)
}

func UpdateSettings(c *gin.Context) {
	var data map[string]string
	if err := c.ShouldBindJSON(&data); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}

	// Validate known keys before writing anything
	for key, rawVal := range data {
		val := strings.TrimSpace(rawVal)
		switch key {
		case "proxy_backend":
			if val != "" && !proxy.IsValidBackend(val) {
				c.JSON(http.StatusBadRequest, gin.H{"detail": "Unsupported proxy backend: " + val})
				return
			}
		case "server_ip":
			if err := proxy.ValidateServerHost(val); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid server_ip: " + err.Error()})
				return
			}
		case "panel_domain":
			if val != "" {
				if err := proxy.ValidateDomain(val); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid panel_domain: " + err.Error()})
					return
				}
			}
		}
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		for key, value := range data {
			value = strings.TrimSpace(value)
			var s database.Setting
			if tx.Where("`key` = ?", key).First(&s).Error != nil {
				if err := tx.Create(&database.Setting{Key: key, Value: value}).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Model(&s).Update("value", value).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to save settings"})
		return
	}

	if _, ok := data["server_ip"]; ok {
		database.ResetExternalIPCache()
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func PullImageHandler(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Backend string `json:"backend"`
		}
		_ = c.ShouldBindJSON(&req)

		backendID := strings.TrimSpace(req.Backend)
		if backendID == "" {
			backendID = activeBackend(cfg)
		}
		if !proxy.IsValidBackend(backendID) {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Unsupported proxy backend: " + backendID})
			return
		}

		backend := proxy.GetBackend(backendID)
		if err := backend.PullImage(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to pull image: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Image pulled: " + backend.Info().Image})
	}
}

// ── Backends ─────────────────────────────────────────────────────────────

func ListBackends(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		active := activeBackend(cfg)
		backends := proxy.AllBackends()
		result := make([]gin.H, 0, len(backends))
		for _, b := range backends {
			result = append(result, gin.H{
				"id":          b.ID,
				"name":        b.Name,
				"lang":        b.Lang,
				"image":       b.Image,
				"description": b.Description,
				"features":    b.Features,
				"active":      b.ID == active,
			})
		}
		c.JSON(http.StatusOK, result)
	}
}

// ── Bot Management ──────────────────────────────────────────────────────

func BotStatus(c *gin.Context) {
	running, lastErr := botmanager.Status()
	c.JSON(http.StatusOK, gin.H{"running": running, "error": lastErr})
}

func BotStart(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := strings.TrimSpace(database.GetSetting("tg_bot_token"))
		if token == "" {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Bot token not configured"})
			return
		}

		adminIDs := strings.TrimSpace(database.GetSetting("tg_admin_ids"))
		panelURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
		botDir := filepath.Join(cfg.BaseDir, "bot")

		if err := botmanager.Start(botDir, token, adminIDs, panelURL, cfg.SecretKey); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": err.Error()})
			return
		}
		_ = database.SetSetting("tg_bot_enabled", "true")
		c.JSON(http.StatusOK, gin.H{"success": true})
	}
}

func BotStop(c *gin.Context) {
	if err := botmanager.Stop(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": err.Error()})
		return
	}
	_ = database.SetSetting("tg_bot_enabled", "false")
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ── SSL Certificates ────────────────────────────────────────────────────

func UploadCert(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		certFile, err := c.FormFile("cert")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Missing cert file"})
			return
		}
		keyFile, err := c.FormFile("key")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Missing key file"})
			return
		}
		if certFile.Size <= 0 || certFile.Size > maxCertFileSize {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid certificate file size (max 1 MB)"})
			return
		}
		if keyFile.Size <= 0 || keyFile.Size > maxCertFileSize {
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid key file size (max 1 MB)"})
			return
		}

		certDir := filepath.Join(cfg.DataDir, "custom-certs")
		if err := os.MkdirAll(certDir, 0700); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to prepare cert directory"})
			return
		}

		// Save to temp files first so an invalid upload never clobbers a working cert
		tmpCert := filepath.Join(certDir, "cert.pem.tmp")
		tmpKey := filepath.Join(certDir, "key.pem.tmp")
		certPath := filepath.Join(certDir, "cert.pem")
		keyPath := filepath.Join(certDir, "key.pem")

		if err := c.SaveUploadedFile(certFile, tmpCert); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to save cert"})
			return
		}
		if err := c.SaveUploadedFile(keyFile, tmpKey); err != nil {
			_ = os.Remove(tmpCert)
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to save key"})
			return
		}

		// Validate cert+key pair
		if _, err := tls.LoadX509KeyPair(tmpCert, tmpKey); err != nil {
			_ = os.Remove(tmpCert)
			_ = os.Remove(tmpKey)
			c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid certificate/key pair: " + err.Error()})
			return
		}

		_ = os.Chmod(tmpCert, 0644)
		_ = os.Chmod(tmpKey, 0600)

		if err := os.Rename(tmpCert, certPath); err != nil {
			_ = os.Remove(tmpCert)
			_ = os.Remove(tmpKey)
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to install cert"})
			return
		}
		if err := os.Rename(tmpKey, keyPath); err != nil {
			_ = os.Remove(tmpKey)
			c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to install key"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Certificate uploaded. Restart required."})
	}
}

func DeleteCert(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		certDir := filepath.Join(cfg.DataDir, "custom-certs")
		_ = os.Remove(filepath.Join(certDir, "cert.pem"))
		_ = os.Remove(filepath.Join(certDir, "key.pem"))
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Certificate removed. Restart required."})
	}
}

func CertInfo(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		certPath := filepath.Join(cfg.DataDir, "custom-certs", "cert.pem")
		certPEM, err := os.ReadFile(certPath)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"installed": false})
			return
		}

		block, _ := pem.Decode(certPEM)
		if block == nil {
			c.JSON(http.StatusOK, gin.H{"installed": true, "error": "Failed to parse PEM"})
			return
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"installed": true, "error": err.Error()})
			return
		}

		domains := cert.DNSNames
		if len(domains) == 0 && cert.Subject.CommonName != "" {
			domains = []string{cert.Subject.CommonName}
		}

		c.JSON(http.StatusOK, gin.H{
			"installed":  true,
			"domains":    domains,
			"issuer":     cert.Issuer.CommonName,
			"not_before": cert.NotBefore.Format("2006-01-02"),
			"not_after":  cert.NotAfter.Format("2006-01-02"),
			"expired":    time.Now().After(cert.NotAfter),
		})
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────

func parseID(c *gin.Context, param string) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(param), 10, 32)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "Invalid ID"})
		return 0, false
	}
	return uint(id), true
}

func activeBackend(cfg *config.Config) string {
	if val := strings.TrimSpace(database.GetSetting("proxy_backend")); val != "" && proxy.IsValidBackend(val) {
		return val
	}
	if cfg != nil && proxy.IsValidBackend(cfg.DefaultBackend) {
		return cfg.DefaultBackend
	}
	return "official"
}
