package database

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

// ── Models ───────────────────────────────────────────────────────────────

type User struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	Username     string `gorm:"uniqueIndex;size:64;not null" json:"username"`
	PasswordHash string `gorm:"size:256;not null" json:"-"`
	CreatedAt    int64  `gorm:"autoCreateTime" json:"created_at"`
}

type Proxy struct {
	ID            uint     `gorm:"primaryKey" json:"id"`
	Name          string   `gorm:"size:128;not null" json:"name"`
	Port          int      `gorm:"uniqueIndex;not null" json:"port"`
	FakeTLSDomain string   `gorm:"size:256;default:google.com" json:"fake_tls_domain"`
	AdTag         string   `gorm:"size:64" json:"ad_tag"`
	Backend       string   `gorm:"size:32;default:official" json:"backend"`
	ContainerID   string   `gorm:"size:128" json:"container_id"`
	Enabled       bool     `gorm:"default:true" json:"enabled"`
	TrafficUp     int64    `gorm:"default:0" json:"traffic_up"`
	TrafficDown   int64    `gorm:"default:0" json:"traffic_down"`
	TrafficLimit  int64    `gorm:"default:0" json:"traffic_total_limit"`
	LastStatUp    int64    `gorm:"default:0" json:"-"`
	LastStatDown  int64    `gorm:"default:0" json:"-"`
	CreatedAt     int64    `gorm:"autoCreateTime" json:"created_at"`
	Clients       []Client `gorm:"foreignKey:ProxyID;constraint:OnDelete:CASCADE" json:"clients,omitempty"`
}

type Client struct {
	ID             uint   `gorm:"primaryKey" json:"id"`
	ProxyID        uint   `gorm:"not null;index" json:"proxy_id"`
	Name           string `gorm:"size:128;not null" json:"name"`
	Secret         string `gorm:"size:256;uniqueIndex;not null" json:"secret"`
	Enabled        bool   `gorm:"default:true" json:"enabled"`
	TrafficUp      int64  `gorm:"default:0" json:"traffic_up"`
	TrafficDown    int64  `gorm:"default:0" json:"traffic_down"`
	TrafficLimit   int64  `gorm:"default:0" json:"traffic_limit"`
	ExpiryTime     int64  `gorm:"default:0" json:"expiry_time"`
	LastOnline     int64  `gorm:"default:0" json:"last_online"`
	LastStatOctets int64  `gorm:"default:0" json:"-"`
	CreatedAt      int64  `gorm:"autoCreateTime" json:"created_at"`
}

type Setting struct {
	ID    uint   `gorm:"primaryKey" json:"id"`
	Key   string `gorm:"uniqueIndex;size:128;not null" json:"key"`
	Value string `gorm:"type:text" json:"value"`
}

// ── Init ─────────────────────────────────────────────────────────────────

func buildDSN(dbPath string) string {
	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	isMemory := dbPath == ":memory:" || strings.Contains(dbPath, "mode=memory")
	if isMemory {
		return dbPath + sep + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	}
	return dbPath + sep + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
}

func InitWithError(dbPath string) error {
	dsn := buildDSN(dbPath)
	gormLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  false,
		},
	)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormLogger,
	})
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("failed to get underlying sql.DB: %w", err)
	}
	// Single writer connection prevents SQLITE_BUSY under concurrent goroutines.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	if err := db.AutoMigrate(&User{}, &Proxy{}, &Client{}, &Setting{}); err != nil {
		return fmt.Errorf("failed to migrate database: %w", err)
	}

	DB = db
	return nil
}

func Init(dbPath string) {
	if err := InitWithError(dbPath); err != nil {
		log.Fatalf("%v", err)
	}
}

func Close() error {
	if DB == nil {
		return nil
	}
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func Seed(username, password string) {
	var count int64
	DB.Model(&User{}).Count(&count)
	if count > 0 {
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("Failed to hash default password: %v", err)
	}
	if err := DB.Create(&User{
		Username:     username,
		PasswordHash: string(hash),
	}).Error; err != nil {
		log.Fatalf("Failed to create default admin user: %v", err)
	}
	log.Printf("Created default admin user: %s", username)
}

// ── Settings helpers ─────────────────────────────────────────────────────

func GetSetting(key string) string {
	var s Setting
	if DB.Where("`key` = ?", key).First(&s).Error == nil {
		return s.Value
	}
	return ""
}

func SetSetting(key, value string) error {
	var s Setting
	if DB.Where("`key` = ?", key).First(&s).Error != nil {
		return DB.Create(&Setting{Key: key, Value: value}).Error
	}
	return DB.Model(&s).Update("value", value).Error
}

// ── Helpers ──────────────────────────────────────────────────────────────

func GetServerIP() string {
	if ip := strings.TrimSpace(GetSetting("server_ip")); ip != "" {
		return ip
	}
	return detectExternalIP()
}

var (
	externalIPMu     sync.RWMutex
	cachedExternalIP string
	externalIPURLs   = []string{
		"https://ifconfig.me/ip",
		"https://api.ipify.org",
		"https://icanhazip.com",
	}
	externalIPClient = &http.Client{Timeout: 3 * time.Second}
)

// ResetExternalIPCache clears the cached detected external IP (useful in tests).
func ResetExternalIPCache() {
	externalIPMu.Lock()
	cachedExternalIP = ""
	externalIPMu.Unlock()
}

func detectExternalIP() string {
	externalIPMu.RLock()
	if cachedExternalIP != "" {
		ip := cachedExternalIP
		externalIPMu.RUnlock()
		return ip
	}
	externalIPMu.RUnlock()

	for _, url := range externalIPURLs {
		resp, err := externalIPClient.Get(url)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		ip := strings.TrimSpace(string(body))
		if net.ParseIP(ip) != nil {
			externalIPMu.Lock()
			cachedExternalIP = ip
			externalIPMu.Unlock()
			return ip
		}
	}
	return "YOUR_SERVER_IP"
}

func GetEnabledSecrets(proxyID uint) []string {
	var clients []Client
	DB.Where("proxy_id = ? AND enabled = ?", proxyID, true).Find(&clients)
	secrets := make([]string, 0, len(clients))
	for _, c := range clients {
		secrets = append(secrets, c.Secret)
	}
	return secrets
}

func GetEnabledClients(proxyID uint) []Client {
	var clients []Client
	DB.Where("proxy_id = ? AND enabled = ?", proxyID, true).Find(&clients)
	return clients
}

func DisableExpiredClients() (int, []Client) {
	now := time.Now().Unix()

	var clients []Client
	if err := DB.Where("expiry_time > 0 AND expiry_time < ? AND enabled = ?", now, true).Find(&clients).Error; err != nil {
		log.Printf("Error querying expired clients: %v", err)
		return 0, nil
	}
	if len(clients) == 0 {
		return 0, nil
	}

	ids := make([]uint, len(clients))
	for i, c := range clients {
		ids[i] = c.ID
	}

	if err := DB.Model(&Client{}).Where("id IN ?", ids).Update("enabled", false).Error; err != nil {
		log.Printf("Error disabling expired clients: %v", err)
		return 0, nil
	}
	return len(clients), clients
}
