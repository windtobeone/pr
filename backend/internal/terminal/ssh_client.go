package terminal

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

var (
	ErrSSHAuthFailed   = errors.New("ssh authentication failed")
	ErrSSHAlgoMismatch = errors.New("ssh algorithm negotiation failed")
)

// IsSSHAuthError reports whether an error indicates SSH credential authentication failure.
func IsSSHAuthError(err error) bool {
	return errors.Is(err, ErrSSHAuthFailed) || (err != nil && strings.Contains(err.Error(), "unable to authenticate"))
}

// IsSSHAlgoMismatchError reports whether an error indicates SSH KEX/cipher/MAC/hostkey algorithm negotiation failure.
func IsSSHAlgoMismatchError(err error) bool {
	return errors.Is(err, ErrSSHAlgoMismatch) || (err != nil && strings.Contains(strings.ToLower(err.Error()), "no common algorithm"))
}

// SSHClient wraps an active SSH PTY shell session as a TerminalConn.
type SSHClient struct {
	client   *ssh.Client
	session  *ssh.Session
	stdin    io.WriteCloser
	pipeR    *io.PipeReader
	encoding string
	once     sync.Once
}

// DialSSH connects to an SSH target, negotiates optional legacy algorithms, requests a PTY, and starts a shell.
func DialSSH(spec ConnectionSpec, cols, rows int) (*SSHClient, error) {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	port := spec.Port
	if port <= 0 {
		port = 22
	}

	authMethods, err := buildSSHAuthMethods(spec)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSSHAuthFailed, err)
	}

	hostPort := net.JoinHostPort(spec.Host, fmt.Sprintf("%d", port))
	hostKeyCb := ssh.InsecureIgnoreHostKey()
	if spec.HostKeyVerifier != nil {
		verifier := spec.HostKeyVerifier
		hostKeyCb = func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			fp := ssh.FingerprintSHA256(key)
			return verifier.VerifyHostKey(hostPort, key.Type(), fp)
		}
	}

	cfg := &ssh.ClientConfig{
		User:            spec.Username,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCb,
		Timeout:         15 * time.Second,
	}

	if spec.LegacySSH {
		cfg.Config = ssh.Config{
			KeyExchanges: []string{
				"curve25519-sha256",
				"curve25519-sha256@libssh.org",
				"ecdh-sha2-nistp256",
				"ecdh-sha2-nistp384",
				"ecdh-sha2-nistp521",
				"diffie-hellman-group14-sha256",
				"diffie-hellman-group14-sha1",
				"diffie-hellman-group1-sha1",
				"diffie-hellman-group-exchange-sha256",
				"diffie-hellman-group-exchange-sha1",
			},
			Ciphers: []string{
				"aes128-gcm@openssh.com",
				"chacha20-poly1305@openssh.com",
				"aes128-ctr",
				"aes192-ctr",
				"aes256-ctr",
				"aes128-cbc",
				"3des-cbc",
			},
			MACs: []string{
				"hmac-sha2-256-etm@openssh.com",
				"hmac-sha2-256",
				"hmac-sha1",
				"hmac-sha1-96",
			},
		}
		cfg.HostKeyAlgorithms = []string{
			ssh.KeyAlgoED25519,
			ssh.KeyAlgoECDSA256,
			ssh.KeyAlgoECDSA384,
			ssh.KeyAlgoECDSA521,
			ssh.KeyAlgoRSASHA512,
			ssh.KeyAlgoRSASHA256,
			ssh.KeyAlgoRSA,
		}
	}

	addr := net.JoinHostPort(spec.Host, fmt.Sprintf("%d", port))
	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, fmt.Errorf("%w: ssh dial %s: %v", ErrSSHAuthFailed, addr, err)
		}
		if strings.Contains(strings.ToLower(err.Error()), "no common algorithm") {
			return nil, fmt.Errorf("%w: ssh dial %s: %v", ErrSSHAlgoMismatch, addr, err)
		}
		return nil, fmt.Errorf("ssh dial %s: %w", addr, err)
	}

	session, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("ssh new session: %w", err)
	}

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("ssh request pty: %w", err)
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("ssh stdin pipe: %w", err)
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("ssh stdout pipe: %w", err)
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("ssh stderr pipe: %w", err)
	}

	if err := session.Shell(); err != nil {
		session.Close()
		client.Close()
		return nil, fmt.Errorf("ssh start shell: %w", err)
	}

	pipeR, pipeW := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(2)
	copyStream := func(src io.Reader) {
		defer wg.Done()
		_, _ = io.Copy(pipeW, src)
	}
	go copyStream(stdout)
	go copyStream(stderr)
	go func() {
		wg.Wait()
		_ = pipeW.Close()
	}()

	return &SSHClient{
		client:   client,
		session:  session,
		stdin:    stdin,
		pipeR:    pipeR,
		encoding: NormalizeEncoding(spec.Encoding),
	}, nil
}

func buildSSHAuthMethods(spec ConnectionSpec) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod

	if spec.AuthType == "private_key" && spec.PrivateKey != "" {
		var signer ssh.Signer
		var err error
		if spec.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(spec.PrivateKey), []byte(spec.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(spec.PrivateKey))
			var missingErr *ssh.PassphraseMissingError
			if err != nil && errors.As(err, &missingErr) && spec.InteractivePrompt != nil {
				passphrase, pErr := spec.InteractivePrompt("Enter passphrase for private key: ", false)
				if pErr != nil {
					return nil, pErr
				}
				signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(spec.PrivateKey), []byte(passphrase))
			}
		}
		if err != nil {
			return nil, fmt.Errorf("parse private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}

	if spec.Password != "" {
		pw := spec.Password
		usedPrefilledPW := false
		methods = append(methods, ssh.Password(pw))
		// Network switches frequently use keyboard-interactive even for password login.
		methods = append(methods, ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			if len(questions) == 0 {
				return nil, nil
			}
			// Use pre-entered password once for standard single password prompt; otherwise prompt live.
			if !usedPrefilledPW && len(questions) == 1 && !echos[0] {
				usedPrefilledPW = true
				return []string{pw}, nil
			}
			if spec.InteractivePrompt != nil {
				return promptKeyboardInteractive(spec.InteractivePrompt, instruction, questions, echos)
			}
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = pw
			}
			return answers, nil
		}))
	} else if spec.AuthType != "private_key" && spec.InteractivePrompt != nil {
		methods = append(methods, ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			if len(questions) == 0 {
				return nil, nil
			}
			return promptKeyboardInteractive(spec.InteractivePrompt, instruction, questions, echos)
		}))
	}

	if len(methods) == 0 {
		methods = append(methods, ssh.Password(""))
	}
	return methods, nil
}

func promptKeyboardInteractive(promptFn InteractivePromptFunc, instruction string, questions []string, echos []bool) ([]string, error) {
	answers := make([]string, len(questions))
	for i, q := range questions {
		echo := true
		if i < len(echos) {
			echo = echos[i]
		}
		label := q
		if i == 0 && strings.TrimSpace(instruction) != "" {
			label = strings.TrimRight(instruction, "\r\n") + "\r\n" + q
		}
		ans, err := promptFn(label, echo)
		if err != nil {
			return nil, err
		}
		answers[i] = ans
	}
	return answers, nil
}

// Read reads UTF-8 output from the SSH session.
func (c *SSHClient) Read(p []byte) (int, error) {
	if c.encoding == "gbk" && len(p) > 2 {
		// Limit raw GBK read to half of p so UTF-8 expansion (up to 1.5x) always fits in p.
		maxRead := len(p) / 2
		n, err := c.pipeR.Read(p[:maxRead])
		if n > 0 {
			decoded := DecodeFromDevice(c.encoding, p[:n])
			copy(p, decoded)
			return len(decoded), err
		}
		return n, err
	}
	return c.pipeR.Read(p)
}

// Write sends terminal input to the SSH session, converting to GBK if configured.
func (c *SSHClient) Write(p []byte) (int, error) {
	payload := EncodeToDevice(c.encoding, p)
	_, err := c.stdin.Write(payload)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Resize sends a window-change request to the remote PTY.
func (c *SSHClient) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return c.session.WindowChange(rows, cols)
}

// Close closes the SSH session and underlying TCP connection.
func (c *SSHClient) Close() error {
	c.once.Do(func() {
		_ = c.stdin.Close()
		_ = c.session.Close()
		_ = c.client.Close()
		_ = c.pipeR.Close()
	})
	return nil
}
