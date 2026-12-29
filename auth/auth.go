package auth

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	secretMu  sync.RWMutex
	secretKey []byte
)

func Init(key string) {
	secretMu.Lock()
	secretKey = []byte(key)
	secretMu.Unlock()
}

func getSecretKey() ([]byte, error) {
	secretMu.RLock()
	defer secretMu.RUnlock()
	if len(secretKey) == 0 {
		return nil, errors.New("auth secret key is not initialized")
	}
	cp := make([]byte, len(secretKey))
	copy(cp, secretKey)
	return cp, nil
}

func HashPassword(password string) (string, error) {
	if len(password) == 0 {
		return "", errors.New("password cannot be empty")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func CheckPassword(password, hash string) bool {
	if hash == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func CreateToken(username string, expiryMinutes int) (string, error) {
	key, err := getSecretKey()
	if err != nil {
		return "", err
	}
	if username == "" {
		return "", errors.New("username cannot be empty")
	}
	if expiryMinutes <= 0 {
		expiryMinutes = 60
	}

	now := time.Now()
	claims := jwt.MapClaims{
		"sub": username,
		"exp": now.Add(time.Duration(expiryMinutes) * time.Minute).Unix(),
		"iat": now.Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(key)
}

func ValidateToken(tokenString string) (string, error) {
	key, err := getSecretKey()
	if err != nil {
		return "", err
	}

	token, err := jwt.Parse(
		tokenString,
		func(t *jwt.Token) (interface{}, error) {
			// Verify signing method to prevent algorithm confusion attacks
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return key, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return "", err
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", jwt.ErrTokenInvalidClaims
	}

	username, ok := claims["sub"].(string)
	if !ok || username == "" {
		return "", jwt.ErrTokenInvalidClaims
	}

	return username, nil
}
