package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	ListenAddr        string
	TLSListenAddr     string
	TLSCertFile       string
	TLSKeyFile        string
	AutoSelfSignedTLS bool
	TLSExtraHosts     []string
	DataDir           string
	MasterKey         [32]byte
	JWTSecret         []byte
	CookieSecure      bool
	Require2FA        bool
	TrustedProxies    []*net.IPNet
}

// Load reads configuration from environment variables and ensures persistent secrets exist.
func Load() (*Config, error) {
	listenAddr := getEnvOrDefault("LISTEN_ADDR", ":8080")
	dataDir := getEnvOrDefault("DATA_DIR", "./data")

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "transcripts"), 0o700); err != nil {
		return nil, fmt.Errorf("create transcripts dir: %w", err)
	}

	masterRaw, err := loadOrCreateSecret(os.Getenv("APP_MASTER_KEY"), filepath.Join(dataDir, ".master.key"), 32)
	if err != nil {
		return nil, fmt.Errorf("load master key: %w", err)
	}
	masterKey := sha256.Sum256([]byte(masterRaw))

	jwtRaw, err := loadOrCreateSecret(os.Getenv("JWT_SECRET"), filepath.Join(dataDir, ".jwt.secret"), 32)
	if err != nil {
		return nil, fmt.Errorf("load jwt secret: %w", err)
	}

	trustedRaw := getEnvOrDefault("TRUSTED_PROXIES", "127.0.0.1,::1")
	trusted, err := parseTrustedProxies(trustedRaw)
	if err != nil {
		return nil, fmt.Errorf("parse TRUSTED_PROXIES: %w", err)
	}

	return &Config{
		ListenAddr:        listenAddr,
		TLSListenAddr:     strings.TrimSpace(os.Getenv("TLS_LISTEN_ADDR")),
		TLSCertFile:       strings.TrimSpace(os.Getenv("TLS_CERT_FILE")),
		TLSKeyFile:        strings.TrimSpace(os.Getenv("TLS_KEY_FILE")),
		AutoSelfSignedTLS: parseBoolEnv("AUTO_SELF_SIGNED_TLS"),
		TLSExtraHosts:     parseCSVEnv(os.Getenv("TLS_EXTRA_HOSTS")),
		DataDir:           dataDir,
		MasterKey:         masterKey,
		JWTSecret:         []byte(jwtRaw),
		CookieSecure:      parseBoolEnv("COOKIE_SECURE"),
		Require2FA:        parseBoolEnv("REQUIRE_2FA"),
		TrustedProxies:    trusted,
	}, nil
}

func parseCSVEnv(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func getEnvOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func parseBoolEnv(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes"
}

func loadOrCreateSecret(envVal, filePath string, byteLen int) (string, error) {
	if trimmed := strings.TrimSpace(envVal); trimmed != "" {
		return trimmed, nil
	}
	if b, err := os.ReadFile(filePath); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s, nil
		}
	}
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	secret := hex.EncodeToString(buf)
	if err := os.WriteFile(filePath, []byte(secret+"\n"), 0o600); err != nil {
		return "", err
	}
	return secret, nil
}

func parseTrustedProxies(raw string) ([]*net.IPNet, error) {
	var nets []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if strings.Contains(p, "/") {
			_, ipNet, err := net.ParseCIDR(p)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", p, err)
			}
			nets = append(nets, ipNet)
			continue
		}
		ip := net.ParseIP(p)
		if ip == nil {
			return nil, fmt.Errorf("invalid IP %q", p)
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return nets, nil
}

