package terminal

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	iac  byte = 255
	dont byte = 254
	do   byte = 253
	wont byte = 252
	will byte = 251
	sb   byte = 250
	se   byte = 240

	optEcho  byte = 1
	optSGA   byte = 3
	optTType byte = 24
	optNAWS  byte = 31

	ttypeIs   byte = 0
	ttypeSend byte = 1
)

type telnetParseState int

const (
	stateData telnetParseState = iota
	stateIAC
	stateCommand
	stateSB
	stateSBIAC
)

// TelnetClient implements an RFC 854 Telnet client with IAC/NAWS/TTYPE negotiation and optional auto-login.
type TelnetClient struct {
	conn        net.Conn
	writeMu     sync.Mutex
	closeOnce   sync.Once
	encoding    string
	cols        int
	rows        int
	nawsEnabled bool

	parseState telnetParseState
	pendingCmd byte
	sbBuf      []byte
	readBuf    []byte

	autoLogin     bool
	username      string
	password      string
	sentUsername  bool
	sentPassword  bool
	promptTailBuf string
}

// DialTelnet opens a TCP connection to a Telnet device and initializes negotiation state.
func DialTelnet(spec ConnectionSpec, cols, rows int) (*TelnetClient, error) {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	port := spec.Port
	if port <= 0 {
		port = 23
	}

	addr := net.JoinHostPort(spec.Host, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("telnet dial %s: %w", addr, err)
	}
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetKeepAlive(true)
		_ = tcpConn.SetKeepAlivePeriod(30 * time.Second)
	}

	tc := &TelnetClient{
		conn:      conn,
		encoding:  NormalizeEncoding(spec.Encoding),
		cols:      cols,
		rows:      rows,
		autoLogin: spec.TelnetAutoLogin && spec.AuthType != "interactive",
		username:  spec.Username,
		password:  spec.Password,
	}

	// Proactively advertise SGA and NAWS capability.
	_ = tc.writeRaw([]byte{iac, will, optNAWS, iac, will, optTType, iac, do, optSGA})
	return tc, nil
}

// Read reads clean terminal output (IAC sequences stripped and negotiated), decoded to UTF-8.
func (c *TelnetClient) Read(p []byte) (int, error) {
	for {
		if len(c.readBuf) > 0 {
			n := copy(p, c.readBuf)
			c.readBuf = c.readBuf[n:]
			return n, nil
		}

		raw := make([]byte, 4096)
		n, err := c.conn.Read(raw)
		if n > 0 {
			clean := c.processIncoming(raw[:n])
			decoded := DecodeFromDevice(c.encoding, clean)
			if c.autoLogin {
				c.maybeAutoLogin(decoded)
			}
			if len(decoded) > 0 {
				c.readBuf = append(c.readBuf, decoded...)
				copied := copy(p, c.readBuf)
				c.readBuf = c.readBuf[copied:]
				return copied, err
			}
		}
		if err != nil {
			return 0, err
		}
	}
}

// Write sends terminal input to the Telnet server, encoding to GBK if needed and escaping 0xFF.
func (c *TelnetClient) Write(p []byte) (int, error) {
	encoded := EncodeToDevice(c.encoding, p)
	var out bytes.Buffer
	out.Grow(len(encoded) + 8)
	for _, b := range encoded {
		if b == iac {
			out.WriteByte(iac)
			out.WriteByte(iac)
		} else {
			out.WriteByte(b)
		}
	}
	if err := c.writeRaw(out.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Resize updates terminal dimensions and sends a Telnet NAWS subnegotiation frame.
func (c *TelnetClient) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	c.cols = cols
	c.rows = rows
	if !c.nawsEnabled {
		return nil
	}
	return c.sendNAWS(cols, rows)
}

// Close closes the underlying TCP connection.
func (c *TelnetClient) Close() error {
	c.closeOnce.Do(func() {
		_ = c.conn.Close()
	})
	return nil
}

func (c *TelnetClient) writeRaw(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.conn.Write(b)
	return err
}

func (c *TelnetClient) sendNAWS(cols, rows int) error {
	var frame [9]byte
	frame[0] = iac
	frame[1] = sb
	frame[2] = optNAWS
	binary.BigEndian.PutUint16(frame[3:5], uint16(cols))
	binary.BigEndian.PutUint16(frame[5:7], uint16(rows))
	frame[7] = iac
	frame[8] = se
	return c.writeRaw(frame[:])
}

func (c *TelnetClient) processIncoming(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for _, b := range data {
		switch c.parseState {
		case stateData:
			if b == iac {
				c.parseState = stateIAC
			} else {
				out = append(out, b)
			}
		case stateIAC:
			switch b {
			case iac:
				out = append(out, iac)
				c.parseState = stateData
			case do, dont, will, wont:
				c.pendingCmd = b
				c.parseState = stateCommand
			case sb:
				c.sbBuf = c.sbBuf[:0]
				c.parseState = stateSB
			default:
				c.parseState = stateData
			}
		case stateCommand:
			c.handleOption(c.pendingCmd, b)
			c.parseState = stateData
		case stateSB:
			if b == iac {
				c.parseState = stateSBIAC
			} else if len(c.sbBuf) < 256 {
				c.sbBuf = append(c.sbBuf, b)
			}
		case stateSBIAC:
			switch b {
			case se:
				c.handleSubnegotiation(c.sbBuf)
				c.sbBuf = c.sbBuf[:0]
				c.parseState = stateData
			case iac:
				if len(c.sbBuf) < 256 {
					c.sbBuf = append(c.sbBuf, iac)
				}
				c.parseState = stateSB
			default:
				c.sbBuf = c.sbBuf[:0]
				c.parseState = stateData
			}
		}
	}
	return out
}

func (c *TelnetClient) handleOption(cmd, opt byte) {
	switch cmd {
	case do:
		switch opt {
		case optNAWS:
			c.nawsEnabled = true
			_ = c.writeRaw([]byte{iac, will, optNAWS})
			_ = c.sendNAWS(c.cols, c.rows)
		case optTType:
			_ = c.writeRaw([]byte{iac, will, optTType})
		case optSGA:
			_ = c.writeRaw([]byte{iac, will, optSGA})
		default:
			_ = c.writeRaw([]byte{iac, wont, opt})
		}
	case will:
		switch opt {
		case optEcho, optSGA:
			_ = c.writeRaw([]byte{iac, do, opt})
		default:
			_ = c.writeRaw([]byte{iac, dont, opt})
		}
	case dont:
		if opt == optNAWS {
			c.nawsEnabled = false
		}
	}
}

func (c *TelnetClient) handleSubnegotiation(payload []byte) {
	if len(payload) >= 2 && payload[0] == optTType && payload[1] == ttypeSend {
		var buf bytes.Buffer
		buf.Write([]byte{iac, sb, optTType, ttypeIs})
		buf.WriteString("xterm-256color")
		buf.Write([]byte{iac, se})
		_ = c.writeRaw(buf.Bytes())
	}
}

func (c *TelnetClient) maybeAutoLogin(text []byte) {
	if len(text) == 0 {
		return
	}
	c.promptTailBuf += string(text)
	if len(c.promptTailBuf) > 256 {
		c.promptTailBuf = c.promptTailBuf[len(c.promptTailBuf)-256:]
	}
	lower := strings.ToLower(strings.TrimSpace(c.promptTailBuf))

	if !c.sentUsername && c.username != "" {
		if strings.HasSuffix(lower, "username:") ||
			strings.HasSuffix(lower, "user name:") ||
			strings.HasSuffix(lower, "login:") ||
			strings.HasSuffix(lower, "login as:") ||
			strings.HasSuffix(lower, "user:") ||
			strings.HasSuffix(lower, "account:") {
			c.sentUsername = true
			c.promptTailBuf = ""
			_ = c.writeRaw(append(EncodeToDevice(c.encoding, []byte(c.username)), '\r', '\n'))
			return
		}
	}
	if !c.sentPassword && c.password != "" {
		if strings.HasSuffix(lower, "password:") ||
			strings.HasSuffix(lower, "pass:") ||
			strings.HasSuffix(lower, "passcode:") {
			c.sentPassword = true
			c.autoLogin = false
			c.promptTailBuf = ""
			_ = c.writeRaw(append(EncodeToDevice(c.encoding, []byte(c.password)), '\r', '\n'))
		}
	}
}

