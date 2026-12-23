package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	TokenTypeSession   = "session"
	TokenTypeChallenge = "totp_challenge"
)

// Claims represents JWT claims for either an authenticated session or a 2FA challenge.
type Claims struct {
	UserID       int64  `json:"uid"`
	Username     string `json:"usr"`
	TokenType    string `json:"typ"`
	TokenVersion int    `json:"ver,omitempty"`
	jwt.RegisteredClaims
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// VerifyPassword compares a plaintext password against a bcrypt hash.
func VerifyPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// EncryptString encrypts plaintext with AES-256-GCM and returns base64(nonce|ciphertext).
func EncryptString(key [32]byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptString decrypts base64(nonce|ciphertext) produced by EncryptString.
func DecryptString(key [32]byte, encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// IssueJWT creates a signed HS256 JWT token for session or 2FA challenge.
func IssueJWT(secret []byte, userID int64, username, tokenType string, tokenVersion int, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := Claims{
		UserID:       userID,
		Username:     username,
		TokenType:    tokenType,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(secret)
}

// ParseJWT validates a JWT and verifies its expected tokenType.
func ParseJWT(secret []byte, tokenStr, expectedType string) (*Claims, error) {
	parsed, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return secret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok || !parsed.Valid || claims.TokenType != expectedType {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}

// GenerateTOTPSecret generates a random 160-bit Base32 secret (no padding) for TOTP.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// BuildTOTPURL formats a standard otpauth:// URI for authenticator apps.
func BuildTOTPURL(issuer, account, secret string) string {
	label := url.PathEscape(fmt.Sprintf("%s:%s", issuer, account))
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

// GenerateTOTPCode computes the 6-digit TOTP code for a Base32 secret at the given timestamp.
func GenerateTOTPCode(secret string, now time.Time) (string, error) {
	normSecret := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(normSecret)
	if err != nil {
		return "", err
	}
	counter := now.UTC().Unix() / 30
	return computeHOTP(key, uint64(counter)), nil
}

// VerifyTOTP validates a 6-digit RFC 6238 TOTP code at the given time with +/-1 step skew.
func VerifyTOTP(secret, code string, now time.Time) bool {
	_, ok := VerifyTOTPWithStep(secret, code, now)
	return ok
}

// VerifyTOTPWithStep validates a 6-digit RFC 6238 TOTP code and returns the matched 30s time step.
func VerifyTOTPWithStep(secret, code string, now time.Time) (int64, bool) {
	cleanCode := strings.TrimSpace(code)
	if len(cleanCode) != 6 {
		return 0, false
	}
	normSecret := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(normSecret)
	if err != nil {
		return 0, false
	}
	counter := now.UTC().Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		step := counter + delta
		expected := computeHOTP(key, uint64(step))
		if subtle.ConstantTimeCompare([]byte(cleanCode), []byte(expected)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func computeHOTP(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	return fmt.Sprintf("%06d", binCode%1_000_000)
}
