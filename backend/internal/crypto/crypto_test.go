package crypto

import (
	"crypto/rand"
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	plain := "SuperSecretSwitchPassword!@#123"
	enc, err := EncryptString(key, plain)
	if err != nil {
		t.Fatalf("EncryptString failed: %v", err)
	}
	if enc == plain || enc == "" {
		t.Fatalf("expected encrypted string, got %q", enc)
	}
	dec, err := DecryptString(key, enc)
	if err != nil {
		t.Fatalf("DecryptString failed: %v", err)
	}
	if dec != plain {
		t.Fatalf("got %q, want %q", dec, plain)
	}

	var wrongKey [32]byte
	wrongKey[0] = key[0] ^ 0xff
	if _, err := DecryptString(wrongKey, enc); err == nil {
		t.Fatal("expected decryption with wrong key to fail")
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := HashPassword("my-strong-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(h, "my-strong-pass") {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword(h, "wrong-pass") {
		t.Fatal("expected wrong password to fail")
	}
}

func TestJWTIssueAndParse(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	tok, err := IssueJWT(secret, 42, "admin", TokenTypeSession, 3, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ParseJWT(secret, tok, TokenTypeSession)
	if err != nil {
		t.Fatalf("ParseJWT failed: %v", err)
	}
	if claims.UserID != 42 || claims.Username != "admin" || claims.TokenVersion != 3 {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if _, err := ParseJWT(secret, tok, TokenTypeChallenge); err == nil {
		t.Fatal("expected token type mismatch to fail")
	}
}

func TestTOTPGenerationAndVerification(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	uri := BuildTOTPURL("NetOpsBastion", "admin", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/NetOpsBastion:admin?") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth url: %s", uri)
	}

	keyBytes, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0).UTC()
	code := computeHOTP(keyBytes, uint64(now.Unix()/30))
	if !VerifyTOTP(secret, code, now) {
		t.Fatal("expected current TOTP code to verify")
	}
	if !VerifyTOTP(secret, code, now.Add(30*time.Second)) {
		t.Fatal("expected +1 step clock skew to verify")
	}
	if VerifyTOTP(secret, "000000", now) && code != "000000" {
		t.Fatal("expected invalid TOTP code to fail")
	}
}

