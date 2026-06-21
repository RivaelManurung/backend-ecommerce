package googleauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

// signToken builds a minimal RS256 JWT signed with priv for tests.
func signToken(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	b64 := func(v any) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	header := b64(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
	payload := b64(claims)
	signingInput := header + "." + payload
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerify(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	const kid = "test-kid"
	const clientID = "my-client.apps.googleusercontent.com"
	keyFn := func(_ context.Context, requestedKid string) (*rsa.PublicKey, error) {
		if requestedKid != kid {
			return nil, ErrUnknownKey
		}
		return &priv.PublicKey, nil
	}
	v := NewVerifier(clientID, keyFn)
	ctx := context.Background()
	future := time.Now().Add(time.Hour).Unix()

	valid := signToken(t, priv, kid, map[string]any{
		"iss": "https://accounts.google.com", "aud": clientID,
		"sub": "12345", "email": "shopper@gmail.com", "email_verified": true,
		"name": "Shopper", "exp": future,
	})
	claims, err := v.Verify(ctx, valid)
	if err != nil {
		t.Fatalf("valid token: unexpected error %v", err)
	}
	if claims.Email != "shopper@gmail.com" || claims.Sub != "12345" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	cases := []struct {
		name   string
		claims map[string]any
		want   error
	}{
		{"wrong aud", map[string]any{"iss": "https://accounts.google.com", "aud": "someone-else", "email": "a@b.com", "exp": future}, ErrWrongAud},
		{"wrong issuer", map[string]any{"iss": "evil.com", "aud": clientID, "email": "a@b.com", "exp": future}, ErrWrongIssuer},
		{"expired", map[string]any{"iss": "accounts.google.com", "aud": clientID, "email": "a@b.com", "exp": time.Now().Add(-time.Hour).Unix()}, ErrExpired},
		{"no email", map[string]any{"iss": "accounts.google.com", "aud": clientID, "exp": future}, ErrBadClaims},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := signToken(t, priv, kid, tc.claims)
			if _, err := v.Verify(ctx, tok); err != tc.want {
				t.Fatalf("want %v got %v", tc.want, err)
			}
		})
	}

	// Tampered signature (signed by a different key) → ErrBadSig.
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	forged := signToken(t, other, kid, map[string]any{
		"iss": "accounts.google.com", "aud": clientID, "email": "a@b.com", "exp": future,
	})
	if _, err := v.Verify(ctx, forged); err != ErrBadSig {
		t.Fatalf("forged: want ErrBadSig got %v", err)
	}

	// Unconfigured/unknown kid → ErrUnknownKey.
	wrongKid := signToken(t, priv, "nope", map[string]any{
		"iss": "accounts.google.com", "aud": clientID, "email": "a@b.com", "exp": future,
	})
	if _, err := v.Verify(ctx, wrongKid); err != ErrUnknownKey {
		t.Fatalf("unknown kid: want ErrUnknownKey got %v", err)
	}
}
