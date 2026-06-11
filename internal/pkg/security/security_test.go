package security

import (
	"testing"
	"time"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("s3cret-pass")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == "s3cret-pass" {
		t.Fatal("password stored in plain text")
	}
	if !CheckPassword(hash, "s3cret-pass") {
		t.Fatal("correct password rejected")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("wrong password accepted")
	}
}

func TestTokenRoundTrip(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	tok, err := SignToken("topsecret", Claims{Sub: "u1", Email: "a@b.c", Role: "admin"}, time.Hour, now)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	claims, err := VerifyToken("topsecret", tok, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Sub != "u1" || claims.Role != "admin" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestTokenRejectsTamperAndExpiry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	tok, _ := SignToken("topsecret", Claims{Sub: "u1", Role: "admin"}, time.Hour, now)

	if _, err := VerifyToken("wrongsecret", tok, now); err == nil {
		t.Fatal("expected signature mismatch to fail")
	}
	if _, err := VerifyToken("topsecret", tok, now.Add(2*time.Hour)); err != ErrExpiredToken {
		t.Fatalf("expected ErrExpiredToken, got %v", err)
	}
	if _, err := VerifyToken("topsecret", "garbage", now); err == nil {
		t.Fatal("expected malformed token to fail")
	}
}
