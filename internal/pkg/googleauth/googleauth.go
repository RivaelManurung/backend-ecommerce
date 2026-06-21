// Package googleauth verifies Google "Sign in with Google" ID tokens (the JWT
// the GIS client hands the browser). It validates the RS256 signature against
// Google's published JWKS, the audience (our OAuth client ID), the issuer and
// expiry — everything needed to trust the email/sub inside. The key source is
// injectable so the verification logic is unit-testable without network access.
package googleauth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	ErrMalformed   = errors.New("malformed id token")
	ErrBadAlg      = errors.New("unexpected signing algorithm")
	ErrUnknownKey  = errors.New("signing key not found")
	ErrBadSig      = errors.New("invalid signature")
	ErrBadClaims   = errors.New("invalid token claims")
	ErrExpired     = errors.New("token expired")
	ErrWrongAud    = errors.New("token audience mismatch")
	ErrWrongIssuer = errors.New("token issuer mismatch")
)

var googleIssuers = map[string]struct{}{
	"accounts.google.com":         {},
	"https://accounts.google.com": {},
}

// Claims is the subset of the ID token we rely on.
type Claims struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Aud           string `json:"aud"`
	Iss           string `json:"iss"`
	Exp           int64  `json:"exp"`
}

// KeyFunc resolves a JWKS key id to its RSA public key.
type KeyFunc func(ctx context.Context, kid string) (*rsa.PublicKey, error)

// Verifier validates ID tokens for one OAuth client ID.
type Verifier struct {
	clientID string
	keyFn    KeyFunc
}

func NewVerifier(clientID string, keyFn KeyFunc) *Verifier {
	return &Verifier{clientID: clientID, keyFn: keyFn}
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

// Verify checks the token end-to-end and returns its claims, or an error.
func (v *Verifier) Verify(ctx context.Context, idToken string) (*Claims, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, ErrMalformed
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrMalformed
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return nil, ErrMalformed
	}
	if hdr.Alg != "RS256" {
		return nil, ErrBadAlg
	}

	pub, err := v.keyFn(ctx, hdr.Kid)
	if err != nil || pub == nil {
		return nil, ErrUnknownKey
	}

	signingInput := parts[0] + "." + parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrMalformed
	}
	sum := sha256.Sum256([]byte(signingInput))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return nil, ErrBadSig
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrMalformed
	}
	var c Claims
	if err := json.Unmarshal(payloadBytes, &c); err != nil {
		return nil, ErrBadClaims
	}
	if _, ok := googleIssuers[c.Iss]; !ok {
		return nil, ErrWrongIssuer
	}
	if c.Aud == "" || c.Aud != v.clientID {
		return nil, ErrWrongAud
	}
	if c.Exp <= time.Now().Unix() {
		return nil, ErrExpired
	}
	if c.Email == "" {
		return nil, ErrBadClaims
	}
	return &c, nil
}

// --- Google JWKS key source ---

type jwk struct {
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Kty string `json:"kty"`
}

type jwkSet struct {
	Keys []jwk `json:"keys"`
}

const googleCertsURL = "https://www.googleapis.com/oauth2/v3/certs"

// GoogleKeyFunc returns a KeyFunc that fetches and caches Google's JWKS. On a
// cache miss (key rotation) it refetches once.
func GoogleKeyFunc() KeyFunc {
	var (
		mu       sync.Mutex
		cache    = map[string]*rsa.PublicKey{}
		fetched  time.Time
		client   = &http.Client{Timeout: 8 * time.Second}
		cacheTTL = 6 * time.Hour
	)
	refresh := func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleCertsURL, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		var set jwkSet
		if err := json.NewDecoder(res.Body).Decode(&set); err != nil {
			return err
		}
		next := map[string]*rsa.PublicKey{}
		for _, k := range set.Keys {
			if k.Kty != "RSA" {
				continue
			}
			if pub, err := rsaPublicKey(k.N, k.E); err == nil {
				next[k.Kid] = pub
			}
		}
		cache = next
		fetched = time.Now()
		return nil
	}
	return func(ctx context.Context, kid string) (*rsa.PublicKey, error) {
		mu.Lock()
		defer mu.Unlock()
		if pub, ok := cache[kid]; ok && time.Since(fetched) < cacheTTL {
			return pub, nil
		}
		if err := refresh(ctx); err != nil {
			return nil, err
		}
		if pub, ok := cache[kid]; ok {
			return pub, nil
		}
		return nil, ErrUnknownKey
	}
}

// rsaPublicKey builds an RSA public key from base64url modulus/exponent.
func rsaPublicKey(nStr, eStr string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, err
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(new(big.Int).SetBytes(eBytes).Int64()),
	}, nil
}
