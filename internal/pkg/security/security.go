// Package security provides password hashing (bcrypt) and stateless signed
// tokens (HMAC-SHA256) built only on the standard library + x/crypto.
package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// GenerateToken returns a cryptographically-random 32-byte token as hex. Used
// for opaque secrets like password-reset tokens.
func GenerateToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// HashToken returns the SHA-256 hex of a token, so only the hash is stored at
// rest (the plaintext token lives only in the emailed link).
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// TokenMatches compares a presented token against a stored hash in constant time.
func TokenMatches(token, storedHash string) bool {
	if storedHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(HashToken(token)), []byte(storedHash)) == 1
}

// HashPassword returns a bcrypt hash of the plain password.
func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword reports whether plain matches the bcrypt hash.
func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// Claims is the token payload.
type Claims struct {
	Sub   string `json:"sub"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Exp   int64  `json:"exp"`
}

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpiredToken = errors.New("token expired")
)

var enc = base64.RawURLEncoding

// SignToken creates a `payload.signature` token valid for ttl.
func SignToken(secret string, c Claims, ttl time.Duration, now time.Time) (string, error) {
	c.Exp = now.Add(ttl).Unix()
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	body := enc.EncodeToString(payload)
	sig := sign(secret, body)
	return body + "." + sig, nil
}

// VerifyToken validates the signature and expiry, returning the claims.
func VerifyToken(secret, token string, now time.Time) (Claims, error) {
	var claims Claims
	body, sig, ok := strings.Cut(token, ".")
	if !ok || body == "" || sig == "" {
		return claims, ErrInvalidToken
	}
	expected := sign(secret, body)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return claims, ErrInvalidToken
	}
	payload, err := enc.DecodeString(body)
	if err != nil {
		return claims, ErrInvalidToken
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return claims, ErrInvalidToken
	}
	if now.Unix() >= claims.Exp {
		return claims, ErrExpiredToken
	}
	return claims, nil
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return enc.EncodeToString(mac.Sum(nil))
}
