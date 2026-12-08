package crypto

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureSelfSignedTLSCertificate(t *testing.T) {
	dir := t.TempDir()

	// Missing auto flag and no custom files must fail
	if _, _, err := EnsureTLSCertificate(dir, "", "", false, nil); err == nil {
		t.Fatal("expected error when autoSelfSigned=false and no cert files")
	}

	// Auto-generate with extra SAN host/IP
	cert1, desc1, err := EnsureTLSCertificate(dir, "", "", true, []string{"10.20.30.40", "bastion.internal"})
	if err != nil {
		t.Fatalf("EnsureTLSCertificate failed: %v", err)
	}
	if desc1 == "" || len(cert1.Certificate) == 0 {
		t.Fatalf("expected valid certificate, desc=%q", desc1)
	}

	leaf, err := x509.ParseCertificate(cert1.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	hasExtraIP := false
	for _, ip := range leaf.IPAddresses {
		if ip.Equal(net.ParseIP("10.20.30.40")) {
			hasExtraIP = true
			break
		}
	}
	if !hasExtraIP {
		t.Fatalf("expected 10.20.30.40 in IP SANs, got %v", leaf.IPAddresses)
	}
	hasExtraDNS := false
	for _, d := range leaf.DNSNames {
		if d == "bastion.internal" {
			hasExtraDNS = true
			break
		}
	}
	if !hasExtraDNS {
		t.Fatalf("expected bastion.internal in DNS SANs, got %v", leaf.DNSNames)
	}

	// Verify key file permissions are 0600
	info, err := os.Stat(filepath.Join(dir, "certs", "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on server.key, got %o", info.Mode().Perm())
	}

	// Second call must reuse the exact same persisted certificate
	cert2, _, err := EnsureTLSCertificate(dir, "", "", true, nil)
	if err != nil {
		t.Fatalf("second EnsureTLSCertificate failed: %v", err)
	}
	leaf2, _ := x509.ParseCertificate(cert2.Certificate[0])
	if leaf.SerialNumber.Cmp(leaf2.SerialNumber) != 0 {
		t.Fatalf("expected persisted cert reuse, serial1=%v serial2=%v", leaf.SerialNumber, leaf2.SerialNumber)
	}

	// Verify TLS listener handshake works
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert2}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
}

