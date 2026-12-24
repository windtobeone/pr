package terminal

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestTelnetClientNegotiationAndIO(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	serverReceived := make(chan []byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		// Send IAC DO NAWS, IAC DO TTYPE, IAC WILL ECHO, then prompt "Username: "
		_, _ = conn.Write([]byte{
			iac, do, optNAWS,
			iac, do, optTType,
			iac, will, optEcho,
		})
		_, _ = conn.Write([]byte("Switch# "))

		buf := make([]byte, 1024)
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var total []byte
		for len(total) < 64 {
			n, rErr := conn.Read(buf)
			if n > 0 {
				total = append(total, buf[:n]...)
				if bytes.Contains(total, []byte("show ver")) {
					break
				}
			}
			if rErr != nil {
				break
			}
		}
		serverReceived <- total
		_, _ = conn.Write([]byte("Version 1.0\r\n"))
	}()

	tc, err := DialTelnet(ConnectionSpec{
		Protocol: "telnet",
		Host:     "127.0.0.1",
		Port:     ln.Addr().(*net.TCPAddr).Port,
		Encoding: "utf-8",
	}, 100, 30)
	if err != nil {
		t.Fatalf("DialTelnet failed: %v", err)
	}
	defer tc.Close()

	buf := make([]byte, 256)
	n, err := tc.Read(buf)
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if string(buf[:n]) != "Switch# " {
		t.Fatalf("got %q, want %q", string(buf[:n]), "Switch# ")
	}

	if _, err := tc.Write([]byte("show ver\r\n")); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	_ = tc.Resize(140, 42)

	got := <-serverReceived
	if !bytes.Contains(got, []byte{iac, will, optNAWS}) {
		t.Fatalf("expected WILL NAWS in server received bytes: %v", got)
	}
	if !bytes.Contains(got, []byte("show ver\r\n")) {
		t.Fatalf("expected command in server received bytes: %q", string(got))
	}
}

func TestTelnetAutoLoginAndInteractiveBypass(t *testing.T) {
	runCase := func(authType string, autoLogin bool) string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()

		received := make(chan string, 1)
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				received <- ""
				return
			}
			defer conn.Close()
			_, _ = conn.Write([]byte("User Access Verification\r\n\r\nUsername: "))

			buf := make([]byte, 512)
			_ = conn.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
			var total []byte
			sentPWPrompt := false
			for {
				n, rErr := conn.Read(buf)
				if n > 0 {
					total = append(total, buf[:n]...)
					if !sentPWPrompt && bytes.Contains(total, []byte("adm\r\n")) {
						sentPWPrompt = true
						_, _ = conn.Write([]byte("Password: "))
					}
					if bytes.Contains(total, []byte("Pass123!\r\n")) {
						break
					}
				}
				if rErr != nil {
					break
				}
			}
			received <- string(total)
		}()

		tc, err := DialTelnet(ConnectionSpec{
			Protocol:        "telnet",
			Host:            "127.0.0.1",
			Port:            ln.Addr().(*net.TCPAddr).Port,
			Username:        "adm",
			AuthType:        authType,
			Password:        "Pass123!",
			TelnetAutoLogin: autoLogin,
			Encoding:        "utf-8",
		}, 120, 36)
		if err != nil {
			t.Fatalf("DialTelnet failed: %v", err)
		}
		defer tc.Close()

		go func() {
			b := make([]byte, 256)
			for {
				if _, err := tc.Read(b); err != nil {
					return
				}
			}
		}()

		return <-received
	}

	gotAuto := runCase("password", true)
	if !strings.Contains(gotAuto, "adm\r\n") || !strings.Contains(gotAuto, "Pass123!\r\n") {
		t.Fatalf("expected telnet auto-login to send username and password with CRLF, got %q", gotAuto)
	}

	gotInteractive := runCase("interactive", true)
	if strings.Contains(gotInteractive, "adm") || strings.Contains(gotInteractive, "Pass123!") {
		t.Fatalf("expected interactive auth_type to suppress telnet auto-login, got %q", gotInteractive)
	}
}

func TestSSHClientMockRoundTrip(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatal(err)
	}

	srvCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "netops" && string(pass) == "secret123" {
				return nil, nil
			}
			return nil, io.EOF
		},
	}
	srvCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, chans, reqs, err := ssh.NewServerConn(conn, srvCfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for newChannel := range chans {
			if newChannel.ChannelType() != "session" {
				_ = newChannel.Reject(ssh.UnknownChannelType, "unknown")
				continue
			}
			ch, chReqs, err := newChannel.Accept()
			if err != nil {
				continue
			}
			go func(in <-chan *ssh.Request) {
				for req := range in {
					switch req.Type {
					case "pty-req", "window-change":
						if req.WantReply {
							_ = req.Reply(true, nil)
						}
					case "shell":
						if req.WantReply {
							_ = req.Reply(true, nil)
						}
						_, _ = ch.Write([]byte("Router>"))
					default:
						if req.WantReply {
							_ = req.Reply(false, nil)
						}
					}
				}
			}(chReqs)
			go func() {
				defer ch.Close()
				buf := make([]byte, 256)
				for {
					n, err := ch.Read(buf)
					if n > 0 {
						_, _ = ch.Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()

	sc, err := DialSSH(ConnectionSpec{
		Protocol:  "ssh",
		Host:      "127.0.0.1",
		Port:      ln.Addr().(*net.TCPAddr).Port,
		Username:  "netops",
		AuthType:  "password",
		Password:  "secret123",
		LegacySSH: true,
		Encoding:  "utf-8",
	}, 120, 36)
	if err != nil {
		t.Fatalf("DialSSH failed: %v", err)
	}
	defer sc.Close()

	buf := make([]byte, 256)
	n, err := sc.Read(buf)
	if err != nil {
		t.Fatalf("SSH Read failed: %v", err)
	}
	if !strings.Contains(string(buf[:n]), "Router>") {
		t.Fatalf("unexpected initial output: %q", string(buf[:n]))
	}
	if _, err := sc.Write([]byte("ping\n")); err != nil {
		t.Fatalf("SSH Write failed: %v", err)
	}
	if err := sc.Resize(132, 40); err != nil {
		t.Fatalf("SSH Resize failed: %v", err)
	}
	n, err = sc.Read(buf)
	if err != nil {
		t.Fatalf("SSH Read echo failed: %v", err)
	}
	if !strings.Contains(string(buf[:n]), "ping") {
		t.Fatalf("expected echoed ping, got %q", string(buf[:n]))
	}
}

func TestGBKEncodingHelpers(t *testing.T) {
	utf8Sample := []byte("华为交换机")
	gbkBytes := EncodeToDevice("gbk", utf8Sample)
	if bytes.Equal(gbkBytes, utf8Sample) {
		t.Fatal("expected GBK bytes to differ from UTF-8")
	}
	roundTrip := DecodeFromDevice("gbk", gbkBytes)
	if string(roundTrip) != string(utf8Sample) {
		t.Fatalf("got %q, want %q", string(roundTrip), string(utf8Sample))
	}
}

type mockHostKeyVerifier struct {
	pinned map[string]string
}

func (m *mockHostKeyVerifier) VerifyHostKey(hostPort, keyType, fingerprint string) error {
	if prev, ok := m.pinned[hostPort]; ok {
		if prev != fingerprint {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	m.pinned[hostPort] = fingerprint
	return nil
}

func TestSSHHostKeyTOFU(t *testing.T) {
	verifier := &mockHostKeyVerifier{pinned: make(map[string]string)}

	startServer := func() (int, func()) {
		privKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		hostSigner, err := ssh.NewSignerFromKey(privKey)
		if err != nil {
			t.Fatal(err)
		}
		srvCfg := &ssh.ServerConfig{NoClientAuth: true}
		srvCfg.AddHostKey(hostSigner)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					defer c.Close()
					_, chans, reqs, err := ssh.NewServerConn(c, srvCfg)
					if err != nil {
						return
					}
					go ssh.DiscardRequests(reqs)
					for chReq := range chans {
						ch, chReqs, err := chReq.Accept()
						if err != nil {
							continue
						}
						go func(in <-chan *ssh.Request) {
							for r := range in {
								if r.WantReply {
									_ = r.Reply(true, nil)
								}
							}
						}(chReqs)
						go func() {
							defer ch.Close()
							_, _ = io.Copy(io.Discard, ch)
						}()
					}
				}(conn)
			}
		}()
		return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
	}

	port, stop1 := startServer()
	sc1, err := DialSSH(ConnectionSpec{
		Protocol:        "ssh",
		Host:            "127.0.0.1",
		Port:            port,
		Username:        "netops",
		AuthType:        "interactive",
		HostKeyVerifier: verifier,
	}, 80, 24)
	if err != nil {
		stop1()
		t.Fatalf("first TOFU DialSSH failed: %v", err)
	}
	_ = sc1.Close()

	// Same host key on reconnect must succeed.
	sc2, err := DialSSH(ConnectionSpec{
		Protocol:        "ssh",
		Host:            "127.0.0.1",
		Port:            port,
		Username:        "netops",
		AuthType:        "interactive",
		HostKeyVerifier: verifier,
	}, 80, 24)
	if err != nil {
		stop1()
		t.Fatalf("second TOFU DialSSH with same key failed: %v", err)
	}
	_ = sc2.Close()
	stop1()

	port2, stop2 := startServer()
	defer stop2()
	verifier.pinned[net.JoinHostPort("127.0.0.1", strconv.Itoa(port2))] = "SHA256:mismatched"
	if _, err := DialSSH(ConnectionSpec{
		Protocol:        "ssh",
		Host:            "127.0.0.1",
		Port:            port2,
		Username:        "netops",
		AuthType:        "interactive",
		HostKeyVerifier: verifier,
	}, 80, 24); err == nil {
		t.Fatal("expected TOFU mismatch to reject SSH connection")
	}
}

func TestSSHKeyboardInteractivePrompt(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatal(err)
	}
	srvCfg := &ssh.ServerConfig{
		KeyboardInteractiveCallback: func(c ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			answers, err := client(c.User(), "Device Auth", []string{"Verification Code: "}, []bool{false})
			if err != nil || len(answers) != 1 || answers[0] != "654321" {
				return nil, io.EOF
			}
			return nil, nil
		},
	}
	srvCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, chans, reqs, err := ssh.NewServerConn(conn, srvCfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for chReq := range chans {
			ch, chReqs, err := chReq.Accept()
			if err != nil {
				continue
			}
			go func(in <-chan *ssh.Request) {
				for r := range in {
					if r.WantReply {
						_ = r.Reply(true, nil)
					}
					if r.Type == "shell" {
						_, _ = ch.Write([]byte("H3C>"))
					}
				}
			}(chReqs)
		}
	}()

	prompted := false
	sc, err := DialSSH(ConnectionSpec{
		Protocol: "ssh",
		Host:     "127.0.0.1",
		Port:     ln.Addr().(*net.TCPAddr).Port,
		Username: "netops",
		AuthType: "interactive",
		InteractivePrompt: func(prompt string, echo bool) (string, error) {
			prompted = true
			if echo {
				t.Fatalf("expected echo=false for verification code prompt")
			}
			return "654321", nil
		},
	}, 80, 24)
	if err != nil {
		t.Fatalf("DialSSH keyboard-interactive failed: %v", err)
	}
	defer sc.Close()
	if !prompted {
		t.Fatal("expected InteractivePrompt callback to be invoked")
	}

	buf := make([]byte, 128)
	n, err := sc.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "H3C>") {
		t.Fatalf("expected H3C> prompt, got %q (err=%v)", string(buf[:n]), err)
	}
}

