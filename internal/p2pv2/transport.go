// Package p2pv2 provides a bounded, defensive transport handshake for the
// separate docufank V2 network. It does not synchronize or validate blocks.
package p2pv2

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/docufank/docufank.chain/internal/quantumdefense"
)

const (
	DefaultMaxMessageBytes = 1 << 20
	MaxAllowedMessageBytes = 16 << 20
)

var (
	ErrInvalidConfig = errors.New("p2pv2: invalid transport configuration")
	ErrProtocol      = errors.New("p2pv2: protocol violation")
	ErrQuarantined   = errors.New("p2pv2: peer is quarantined")
)

type Config struct {
	NetworkID        string
	ProtocolVersion  uint32
	GenesisHash      string
	MaxMessageBytes  int
	HandshakeTimeout time.Duration
	ReadTimeout      time.Duration
	WriteTimeout     time.Duration
	Guard            *quantumdefense.Guard
}

type Hello struct {
	NetworkID       string `json:"network_id"`
	ProtocolVersion uint32 `json:"protocol_version"`
	GenesisHash     string `json:"genesis_hash"`
	Height          uint64 `json:"height"`
	TipHash         string `json:"tip_hash"`
}

type Message struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type Session struct {
	conn    net.Conn
	reader  *bufio.Reader
	config  Config
	peer    string
	writeMu sync.Mutex
}

func normalizeConfig(c Config) (Config, error) {
	c.NetworkID = strings.TrimSpace(c.NetworkID)
	if c.NetworkID == "" || len(c.NetworkID) > 128 || c.ProtocolVersion == 0 || !validHash(c.GenesisHash) {
		return Config{}, ErrInvalidConfig
	}
	c.GenesisHash = strings.ToLower(c.GenesisHash)
	if c.MaxMessageBytes == 0 {
		c.MaxMessageBytes = DefaultMaxMessageBytes
	}
	if c.MaxMessageBytes < 256 || c.MaxMessageBytes > MaxAllowedMessageBytes {
		return Config{}, fmt.Errorf("%w: message size must be 256..%d bytes", ErrInvalidConfig, MaxAllowedMessageBytes)
	}
	if c.HandshakeTimeout <= 0 {
		c.HandshakeTimeout = 10 * time.Second
	}
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = 2 * time.Minute
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = 10 * time.Second
	}
	return c, nil
}

func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(s)
	return err == nil && len(decoded) == 32
}

// Handshake exchanges a version message before returning an established
// session. Both endpoints must call Handshake concurrently on their sockets.
func Handshake(ctx context.Context, conn net.Conn, config Config, local Hello) (*Session, error) {
	if conn == nil {
		return nil, fmt.Errorf("%w: nil connection", ErrInvalidConfig)
	}
	c, err := normalizeConfig(config)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	peer := conn.RemoteAddr().String()
	if peer == "" {
		peer = "unknown-peer"
	}
	if c.Guard != nil {
		if quarantined, until := c.Guard.IsQuarantined(peer); quarantined {
			_ = conn.Close()
			return nil, fmt.Errorf("%w until %s", ErrQuarantined, until.UTC().Format(time.RFC3339))
		}
	}
	local.NetworkID = c.NetworkID
	local.ProtocolVersion = c.ProtocolVersion
	local.GenesisHash = c.GenesisHash
	local.TipHash = strings.ToLower(local.TipHash)
	if !validHash(local.TipHash) || local.Height == 0 && !strings.EqualFold(local.TipHash, c.GenesisHash) {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: invalid local chain tip", ErrInvalidConfig)
	}

	deadline := time.Now().Add(c.HandshakeTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stopCancel()

	s := &Session{
		conn:   conn,
		reader: bufio.NewReaderSize(conn, c.MaxMessageBytes+1),
		config: c,
		peer:   peer,
	}

	// Write concurrently with the read: this supports full-duplex sockets and
	// in-memory net.Pipe tests, where simultaneous writes otherwise deadlock.
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- s.writeRaw(Message{Type: "hello", Payload: mustJSON(local)})
	}()
	msg, readErr := s.readRaw()
	writeErr := <-writeDone
	if writeErr != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("send handshake: %w", writeErr)
	}
	if readErr != nil {
		s.observe(quantumdefense.ThreatMalformedMessage)
		_ = conn.Close()
		return nil, fmt.Errorf("receive handshake: %w", readErr)
	}
	if msg.Type != "hello" {
		s.observe(quantumdefense.ThreatProtocolViolation)
		_ = conn.Close()
		return nil, fmt.Errorf("%w: expected hello", ErrProtocol)
	}
	var remote Hello
	if err := json.Unmarshal(msg.Payload, &remote); err != nil {
		s.observe(quantumdefense.ThreatMalformedMessage)
		_ = conn.Close()
		return nil, fmt.Errorf("%w: invalid hello payload: %v", ErrProtocol, err)
	}
	if remote.NetworkID != c.NetworkID || !strings.EqualFold(remote.GenesisHash, c.GenesisHash) {
		s.observe(quantumdefense.ThreatProtocolViolation)
		_ = conn.Close()
		return nil, fmt.Errorf("%w: network ID or Genesis identity mismatch", ErrProtocol)
	}
	if remote.ProtocolVersion != c.ProtocolVersion {
		s.observe(quantumdefense.ThreatProtocolViolation)
		_ = conn.Close()
		return nil, fmt.Errorf("%w: unsupported protocol version %d", ErrProtocol, remote.ProtocolVersion)
	}
	if !validHash(remote.TipHash) || remote.Height == 0 && !strings.EqualFold(remote.TipHash, c.GenesisHash) {
		s.observe(quantumdefense.ThreatProtocolViolation)
		_ = conn.Close()
		return nil, fmt.Errorf("%w: invalid remote chain tip", ErrProtocol)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (s *Session) observe(threat quantumdefense.ThreatClass) {
	if s.config.Guard != nil {
		_, _ = s.config.Guard.Observe(s.peer, threat)
	}
}

func (s *Session) writeRaw(msg Message) error {
	if msg.Type == "" {
		return fmt.Errorf("%w: empty message type", ErrProtocol)
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if len(data) > s.config.MaxMessageBytes {
		return fmt.Errorf("%w: outbound message too large", ErrProtocol)
	}
	data = append(data, '\n')
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.conn.SetWriteDeadline(time.Now().Add(s.config.WriteTimeout)); err != nil {
		return err
	}
	for len(data) > 0 {
		n, err := s.conn.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("p2pv2: zero-byte write")
		}
		data = data[n:]
	}
	return nil
}

func (s *Session) readRaw() (Message, error) {
	frame, err := s.reader.ReadSlice('\n')
	if err != nil {
		return Message{}, err
	}
	if len(frame)-1 > s.config.MaxMessageBytes {
		return Message{}, fmt.Errorf("%w: inbound message too large", ErrProtocol)
	}
	var msg Message
	if err := json.Unmarshal(frame[:len(frame)-1], &msg); err != nil {
		return Message{}, fmt.Errorf("%w: malformed JSON: %v", ErrProtocol, err)
	}
	if msg.Type == "" {
		return Message{}, fmt.Errorf("%w: empty message type", ErrProtocol)
	}
	return msg, nil
}

// Send writes one bounded JSON message. Application payload validation remains
// the responsibility of the V2 protocol layer.
func (s *Session) Send(messageType string, payload any) error {
	if s == nil || s.conn == nil {
		return errors.New("p2pv2: session is closed")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if len(raw) > s.config.MaxMessageBytes {
		return fmt.Errorf("%w: payload too large", ErrProtocol)
	}
	return s.writeRaw(Message{Type: messageType, Payload: raw})
}

// Receive reads one bounded message. Malformed input is recorded with the
// optional local Quantum Defense guard and closes the offending session.
func (s *Session) Receive() (Message, error) {
	if s == nil || s.conn == nil {
		return Message{}, errors.New("p2pv2: session is closed")
	}
	_ = s.conn.SetReadDeadline(time.Now().Add(s.config.ReadTimeout))
	msg, err := s.readRaw()
	if err != nil {
		s.observe(quantumdefense.ThreatMalformedMessage)
		_ = s.conn.Close()
		return Message{}, err
	}
	return msg, nil
}

func (s *Session) Peer() string {
	if s == nil {
		return ""
	}
	return s.peer
}

func (s *Session) Close() error {
	if s == nil || s.conn == nil {
		return nil
	}
	return s.conn.Close()
}
