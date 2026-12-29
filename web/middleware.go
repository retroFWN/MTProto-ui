package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"mtproxy-panel/auth"
	"mtproxy-panel/config"
	"mtproxy-panel/database"

	"github.com/gin-gonic/gin"
)

const userKey = "currentUser"

// ── Security headers ────────────────────────────────────────────────────

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Next()
	}
}

func isSecureRequest(c *gin.Context, cfg *config.Config) bool {
	if c.Request.TLS != nil {
		return true
	}
	if cfg != nil && cfg.Domain != "" {
		return true
	}
	return strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
}

func ensureCSRFCookie(c *gin.Context, secure bool) string {
	if existing, err := c.Cookie("csrf_token"); err == nil && len(existing) >= 16 {
		return existing
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("csrf_token", token, 3600*24, "/", "", secure, false)
	return token
}

// ── Rate limiter for login ──────────────────────────────────────────────

type loginAttempt struct {
	count        int
	lastAttempt  time.Time
	blockedUntil time.Time
}

const (
	maxLoginAttempts   = 5
	loginBlockDuration = 5 * time.Minute
	loginAttemptWindow = 15 * time.Minute
	loginCleanupEvery  = 5 * time.Minute
	maxTrackedLoginIPs = 10000
)

type loginRateLimiter struct {
	mu          sync.Mutex
	attempts    map[string]*loginAttempt
	lastCleanup time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		attempts:    make(map[string]*loginAttempt),
		lastCleanup: time.Now(),
	}
}

func (l *loginRateLimiter) evictExpiredLocked(now time.Time) {
	for ip, a := range l.attempts {
		if now.After(a.blockedUntil) && now.Sub(a.lastAttempt) > loginAttemptWindow {
			delete(l.attempts, ip)
		}
	}
}

func (l *loginRateLimiter) cleanupLocked(now time.Time) {
	if now.Sub(l.lastCleanup) < loginCleanupEvery {
		return
	}
	l.lastCleanup = now
	l.evictExpiredLocked(now)
}

func (l *loginRateLimiter) ensureCapacityLocked(now time.Time) {
	if len(l.attempts) < maxTrackedLoginIPs {
		return
	}
	l.lastCleanup = now
	l.evictExpiredLocked(now)
	if len(l.attempts) < maxTrackedLoginIPs {
		return
	}
	// Still full under flood: evict oldest unblocked entries (or oldest overall).
	oldestIP := ""
	var oldestTime time.Time
	for ip, a := range l.attempts {
		if oldestIP == "" || a.lastAttempt.Before(oldestTime) {
			oldestIP = ip
			oldestTime = a.lastAttempt
		}
	}
	if oldestIP != "" {
		delete(l.attempts, oldestIP)
	}
}

// LoginRateLimit blocks IPs after too many failed login attempts.
func LoginRateLimit() gin.HandlerFunc {
	limiter := newLoginRateLimiter()

	return func(c *gin.Context) {
		ip := c.ClientIP()
		now := time.Now()

		limiter.mu.Lock()
		limiter.cleanupLocked(now)
		if a, exists := limiter.attempts[ip]; exists && now.Before(a.blockedUntil) {
			remaining := int(time.Until(a.blockedUntil).Seconds())
			if remaining < 1 {
				remaining = 1
			}
			limiter.mu.Unlock()
			c.JSON(http.StatusTooManyRequests, gin.H{
				"detail":      "Too many login attempts. Try again later.",
				"retry_after": remaining,
			})
			c.Abort()
			return
		}
		limiter.mu.Unlock()

		c.Next()

		// Track outcome under fresh map lookup to avoid stale pointer races.
		status := c.Writer.Status()
		if status == http.StatusUnauthorized {
			now = time.Now()
			limiter.mu.Lock()
			a, exists := limiter.attempts[ip]
			if !exists {
				limiter.ensureCapacityLocked(now)
				a = &loginAttempt{}
				limiter.attempts[ip] = a
			}
			if !a.lastAttempt.IsZero() && now.Sub(a.lastAttempt) > loginAttemptWindow {
				a.count = 0
			}
			a.lastAttempt = now
			a.count++
			if a.count >= maxLoginAttempts {
				a.blockedUntil = now.Add(loginBlockDuration)
				a.count = 0
			}
			limiter.mu.Unlock()
		} else if status == http.StatusOK {
			limiter.mu.Lock()
			delete(limiter.attempts, ip)
			limiter.mu.Unlock()
		}
	}
}

func extractToken(c *gin.Context) (token string, fromBearer bool) {
	// 1. Cookie
	if t, err := c.Cookie("access_token"); err == nil && t != "" {
		return t, false
	}
	// 2. Authorization header
	if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	return "", false
}

func authenticate(c *gin.Context) (*database.User, bool) {
	token, fromBearer := extractToken(c)
	if token == "" {
		return nil, false
	}

	username, err := auth.ValidateToken(token)
	if err != nil || username == "" {
		return nil, false
	}

	var user database.User
	if database.DB.Where("username = ?", username).First(&user).Error != nil {
		return nil, false
	}
	return &user, fromBearer
}

// PageAuth redirects to login page if not authenticated.
func PageAuth(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, _ := authenticate(c)
		if user == nil {
			c.Redirect(http.StatusFound, "/")
			c.Abort()
			return
		}
		ensureCSRFCookie(c, isSecureRequest(c, cfg))
		c.Set(userKey, user)
		c.Next()
	}
}

// APIAuth returns 401 JSON if not authenticated.
func APIAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, fromBearer := authenticate(c)
		if user == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"detail": "Not authenticated"})
			c.Abort()
			return
		}
		c.Set(userKey, user)
		c.Set("authBearer", fromBearer)
		c.Next()
	}
}

// BotAuth validates X-Bot-Token header against the panel's secret key.
func BotAuth(secretKey string) gin.HandlerFunc {
	expected := []byte(secretKey)
	return func(c *gin.Context) {
		token := c.GetHeader("X-Bot-Token")
		if len(expected) == 0 || subtle.ConstantTimeCompare([]byte(token), expected) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"detail": "Invalid bot token"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// ── CSRF protection (double-submit cookie) ──────────────────────────────

func CSRFProtection(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Bearer-token API clients are not vulnerable to cookie-based CSRF.
		if isBearer, _ := c.Get("authBearer"); isBearer == true {
			c.Next()
			return
		}

		// Skip safe methods and ensure CSRF cookie is set.
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			ensureCSRFCookie(c, isSecureRequest(c, cfg))
			c.Next()
			return
		}

		// For state-changing methods: verify X-CSRF-Token header matches cookie.
		cookie, err := c.Cookie("csrf_token")
		if err != nil || cookie == "" {
			c.JSON(http.StatusForbidden, gin.H{"detail": "CSRF token missing"})
			c.Abort()
			return
		}

		header := c.GetHeader("X-CSRF-Token")
		if header == "" || subtle.ConstantTimeCompare([]byte(header), []byte(cookie)) != 1 {
			c.JSON(http.StatusForbidden, gin.H{"detail": "CSRF token invalid"})
			c.Abort()
			return
		}

		c.Next()
	}
}

func currentUser(c *gin.Context) *database.User {
	u, _ := c.Get(userKey)
	if user, ok := u.(*database.User); ok {
		return user
	}
	return nil
}
