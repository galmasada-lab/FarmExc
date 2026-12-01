// Package ws is a small RFC 6455 WebSocket implementation (server upgrade plus a client for tests
// and internal tools), standard library only. It supports text/binary messages, fragmentation,
// ping/pong and the close handshake; extensions (compression) are not negotiated.
package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Opcodes.
const (
	OpContinuation = 0x0
	OpText         = 0x1
	OpBinary       = 0x2
	OpClose        = 0x8
	OpPing         = 0x9
	OpPong         = 0xA
)

// Close codes.
const (
	CloseNormal       = 1000
	CloseGoingAway    = 1001
	CloseProtocol     = 1002
	CloseInvalidData  = 1007
	ClosePolicy       = 1008
	CloseTooBig       = 1009
	CloseInternalErr  = 1011
	closeNoStatusRcvd = 1005
)

const guid = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// DefaultMaxMessage bounds a reassembled message.
const DefaultMaxMessage = 64 << 10

var (
	// ErrClosed is returned after a close frame was received or sent.
	ErrClosed = errors.New("ws: connection closed")
	// ErrProtocol is a framing violation by the peer.
	ErrProtocol = errors.New("ws: protocol error")
	// ErrTooBig is a message over the size limit.
	ErrTooBig = errors.New("ws: message too big")
)

// CloseError carries the peer's close code.
type CloseError struct {
	Code   int
	Reason string
}

func (e *CloseError) Error() string {
	return fmt.Sprintf("ws: closed by peer (%d %s)", e.Code, e.Reason)
}

// Conn is one WebSocket connection. Reads must come from one goroutine; writes are serialised.
type Conn struct {
	c          net.Conn
	br         *bufio.Reader
	client     bool // client frames are masked
	MaxMessage int
	// IdleTimeout, if set, fails a read when no frame (data, ping, pong or close) arrives in time.
	IdleTimeout time.Duration

	wmu    sync.Mutex
	closed bool
}

// AcceptKey computes Sec-WebSocket-Accept for a client key.
func AcceptKey(key string) string {
	h := sha1.Sum([]byte(key + guid))
	return base64.StdEncoding.EncodeToString(h[:])
}

func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}

// SameOrigin allows requests without an Origin header (non-browser clients) and browser requests
// whose Origin host equals the request host.
func SameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// Upgrade performs the server handshake. checkOrigin may be nil for SameOrigin.
func Upgrade(w http.ResponseWriter, r *http.Request, checkOrigin func(*http.Request) bool) (*Conn, error) {
	if checkOrigin == nil {
		checkOrigin = SameOrigin
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	raw, kerr := base64.StdEncoding.DecodeString(key)
	switch {
	case r.Method != http.MethodGet:
		http.Error(w, "websocket: GET required", http.StatusMethodNotAllowed)
		return nil, ErrProtocol
	case !headerHas(r.Header, "Connection", "upgrade") || !headerHas(r.Header, "Upgrade", "websocket"):
		http.Error(w, "websocket: upgrade required", http.StatusUpgradeRequired)
		return nil, ErrProtocol
	case r.Header.Get("Sec-WebSocket-Version") != "13":
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, "websocket: version 13 required", http.StatusUpgradeRequired)
		return nil, ErrProtocol
	case kerr != nil || len(raw) != 16:
		http.Error(w, "websocket: bad key", http.StatusBadRequest)
		return nil, ErrProtocol
	case !checkOrigin(r):
		http.Error(w, "websocket: origin not allowed", http.StatusForbidden)
		return nil, ErrProtocol
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "websocket: hijack unsupported", http.StatusInternalServerError)
		return nil, ErrProtocol
	}
	c, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + AcceptKey(key) + "\r\n\r\n"
	if _, err := c.Write([]byte(resp)); err != nil {
		c.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return &Conn{c: c, br: brw.Reader, MaxMessage: DefaultMaxMessage}, nil
}

// Dial opens a client connection to a ws:// URL (no TLS; for tests and local tools).
func Dial(rawURL string, header http.Header) (*Conn, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "ws" {
		return nil, fmt.Errorf("ws: dial needs a ws:// URL")
	}
	c, err := net.DialTimeout("tcp", u.Host, 5*time.Second)
	if err != nil {
		return nil, err
	}
	var kb [16]byte
	_, _ = rand.Read(kb[:])
	key := base64.StdEncoding.EncodeToString(kb[:])
	req := &http.Request{Method: "GET", URL: u, Host: u.Host, Header: http.Header{}, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", key)
	req.Header.Set("Sec-WebSocket-Version", "13")
	if err := req.Write(c); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Sec-WebSocket-Accept") != AcceptKey(key) {
		c.Close()
		return nil, fmt.Errorf("ws: handshake failed: %s", resp.Status)
	}
	return &Conn{c: c, br: br, client: true, MaxMessage: DefaultMaxMessage}, nil
}

// SetReadDeadline sets the underlying read deadline.
func (c *Conn) SetReadDeadline(t time.Time) error { return c.c.SetReadDeadline(t) }

// RemoteAddr of the peer.
func (c *Conn) RemoteAddr() net.Addr { return c.c.RemoteAddr() }

// Close closes the TCP connection without a handshake.
func (c *Conn) Close() error { return c.c.Close() }

func (c *Conn) writeFrame(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed {
		return ErrClosed
	}
	if op == OpClose {
		c.closed = true
	}
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	var maskBit byte
	if c.client {
		maskBit = 0x80
	}
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, maskBit|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, maskBit|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, maskBit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	if c.client {
		var mk [4]byte
		_, _ = rand.Read(mk[:])
		hdr = append(hdr, mk[:]...)
		masked := make([]byte, n)
		for i := range payload {
			masked[i] = payload[i] ^ mk[i&3]
		}
		payload = masked
	}
	_ = c.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.c.Write(append(hdr, payload...)); err != nil {
		return err
	}
	return nil
}

// WriteMessage sends one unfragmented data message.
func (c *Conn) WriteMessage(op byte, data []byte) error {
	if op != OpText && op != OpBinary {
		return ErrProtocol
	}
	return c.writeFrame(op, data)
}

// Ping sends a ping.
func (c *Conn) Ping(data []byte) error { return c.writeFrame(OpPing, data) }

// WriteClose sends a close frame; no further writes are possible.
func (c *Conn) WriteClose(code int, reason string) error {
	if len(reason) > 123 {
		reason = reason[:123]
	}
	b := binary.BigEndian.AppendUint16(nil, uint16(code))
	return c.writeFrame(OpClose, append(b, reason...))
}

type frame struct {
	fin     bool
	op      byte
	payload []byte
}

func (c *Conn) readFrame(limit int) (frame, error) {
	if c.IdleTimeout > 0 {
		_ = c.c.SetReadDeadline(time.Now().Add(c.IdleTimeout))
	}
	var h [2]byte
	if _, err := io.ReadFull(c.br, h[:]); err != nil {
		return frame{}, err
	}
	f := frame{fin: h[0]&0x80 != 0, op: h[0] & 0x0F}
	if h[0]&0x70 != 0 { // RSV bits: no extensions negotiated
		return f, ErrProtocol
	}
	masked := h[1]&0x80 != 0
	if masked == c.client { // clients must mask, servers must not
		return f, ErrProtocol
	}
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return f, err
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return f, err
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	control := f.op >= 0x8
	if control && (n > 125 || !f.fin) {
		return f, ErrProtocol
	}
	if n > uint64(limit) {
		return f, ErrTooBig
	}
	var mk [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, mk[:]); err != nil {
			return f, err
		}
	}
	f.payload = make([]byte, n)
	if _, err := io.ReadFull(c.br, f.payload); err != nil {
		return f, err
	}
	if masked {
		for i := range f.payload {
			f.payload[i] ^= mk[i&3]
		}
	}
	return f, nil
}

// ReadMessage returns the next complete data message, answering pings and the close handshake.
// On a protocol violation it sends the matching close frame and returns the error.
func (c *Conn) ReadMessage() (byte, []byte, error) {
	var (
		op  byte
		msg []byte
	)
	for {
		f, err := c.readFrame(c.MaxMessage - len(msg))
		if err != nil {
			switch err {
			case ErrProtocol:
				_ = c.WriteClose(CloseProtocol, "protocol error")
			case ErrTooBig:
				_ = c.WriteClose(CloseTooBig, "message too big")
			}
			return 0, nil, err
		}
		switch f.op {
		case OpPing:
			if err := c.writeFrame(OpPong, f.payload); err != nil {
				return 0, nil, err
			}
			continue
		case OpPong:
			continue
		case OpClose:
			code, reason := closeNoStatusRcvd, ""
			if len(f.payload) == 1 {
				_ = c.WriteClose(CloseProtocol, "bad close frame")
				return 0, nil, ErrProtocol
			}
			if len(f.payload) >= 2 {
				code, reason = int(binary.BigEndian.Uint16(f.payload)), string(f.payload[2:])
			}
			_ = c.WriteClose(CloseNormal, "")
			return 0, nil, &CloseError{Code: code, Reason: reason}
		case OpText, OpBinary:
			if op != 0 {
				_ = c.WriteClose(CloseProtocol, "expected continuation")
				return 0, nil, ErrProtocol
			}
			op = f.op
		case OpContinuation:
			if op == 0 {
				_ = c.WriteClose(CloseProtocol, "unexpected continuation")
				return 0, nil, ErrProtocol
			}
		default:
			_ = c.WriteClose(CloseProtocol, "unknown opcode")
			return 0, nil, ErrProtocol
		}
		msg = append(msg, f.payload...)
		if f.fin {
			if op == OpText && !utf8.Valid(msg) {
				_ = c.WriteClose(CloseInvalidData, "invalid UTF-8")
				return 0, nil, ErrProtocol
			}
			return op, msg, nil
		}
	}
}
