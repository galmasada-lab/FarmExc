package ws

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAcceptKeyRFCExample(t *testing.T) {
	if got := AcceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatal(got)
	}
}

func echoServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			op, msg, err := c.ReadMessage()
			if err != nil {
				return
			}
			if err := c.WriteMessage(op, msg); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func wsURL(s *httptest.Server) string { return "ws" + strings.TrimPrefix(s.URL, "http") }

func TestEchoSizes(t *testing.T) {
	srv := echoServer(t)
	c, err := Dial(wsURL(srv), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, n := range []int{0, 1, 125, 126, 127, 65535, DefaultMaxMessage} {
		msg := bytes.Repeat([]byte("a"), n)
		if err := c.WriteMessage(OpText, msg); err != nil {
			t.Fatal(err)
		}
		op, got, err := c.ReadMessage()
		if err != nil || op != OpText || !bytes.Equal(got, msg) {
			t.Fatalf("size %d: op %d len %d err %v", n, op, len(got), err)
		}
	}
	if err := c.WriteMessage(OpBinary, []byte{0, 1, 2, 255}); err != nil {
		t.Fatal(err)
	}
	if op, got, _ := c.ReadMessage(); op != OpBinary || !bytes.Equal(got, []byte{0, 1, 2, 255}) {
		t.Fatalf("binary %d %v", op, got)
	}
}

func TestTooBigClosesWith1009(t *testing.T) {
	c, err := Dial(wsURL(echoServer(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.WriteMessage(OpText, bytes.Repeat([]byte("a"), DefaultMaxMessage+1))
	_, _, err = c.ReadMessage()
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != CloseTooBig {
		t.Fatalf("want close 1009, got %v", err)
	}
}

func TestCloseHandshake(t *testing.T) {
	c, err := Dial(wsURL(echoServer(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.WriteClose(CloseNormal, "bye"); err != nil {
		t.Fatal(err)
	}
	_, _, err = c.ReadMessage()
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != CloseNormal {
		t.Fatalf("want close echo, got %v", err)
	}
	if err := c.WriteMessage(OpText, []byte("x")); err != ErrClosed {
		t.Fatalf("write after close: %v", err)
	}
}

// raw is a hand-driven client for frames Dial would never produce.
type raw struct {
	c  net.Conn
	br *bufio.Reader
}

func dialRaw(t *testing.T, srv *httptest.Server) *raw {
	t.Helper()
	c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n"))
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 101 || resp.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("handshake %v %v", resp, err)
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return &raw{c: c, br: br}
}

func (r *raw) send(fin bool, op byte, mask bool, payload []byte) {
	b0 := op
	if fin {
		b0 |= 0x80
	}
	hdr := []byte{b0}
	m := byte(0)
	if mask {
		m = 0x80
	}
	hdr = append(hdr, m|byte(len(payload)))
	if mask {
		key := []byte{1, 2, 3, 4}
		hdr = append(hdr, key...)
		p := append([]byte(nil), payload...)
		for i := range p {
			p[i] ^= key[i&3]
		}
		payload = p
	}
	r.c.Write(append(hdr, payload...))
}

func (r *raw) read() (byte, []byte) {
	var h [2]byte
	if _, err := r.br.Read(h[:1]); err != nil {
		return 0xFF, nil
	}
	r.br.Read(h[1:])
	p := make([]byte, h[1]&0x7F)
	r.br.Read(p)
	return h[0] & 0x0F, p
}

func closeCode(p []byte) int {
	if len(p) < 2 {
		return 0
	}
	return int(binary.BigEndian.Uint16(p))
}

func TestFragmentsAndPing(t *testing.T) {
	r := dialRaw(t, echoServer(t))
	r.send(false, OpText, true, []byte("hel"))
	r.send(true, OpPing, true, []byte("p")) // control frame between fragments
	r.send(true, OpContinuation, true, []byte("lo"))
	if op, p := r.read(); op != OpPong || string(p) != "p" {
		t.Fatalf("pong: %d %q", op, p)
	}
	if op, p := r.read(); op != OpText || string(p) != "hello" {
		t.Fatalf("reassembled: %d %q", op, p)
	}
}

func TestProtocolViolations(t *testing.T) {
	cases := map[string]func(r *raw){
		"unmasked client frame":  func(r *raw) { r.send(true, OpText, false, []byte("x")) },
		"rsv bit":                func(r *raw) { r.c.Write([]byte{0xC1, 0x80, 0, 0, 0, 0}) },
		"orphan continuation":    func(r *raw) { r.send(true, OpContinuation, true, []byte("x")) },
		"unknown opcode":         func(r *raw) { r.send(true, 0x3, true, []byte("x")) },
		"fragmented control":     func(r *raw) { r.send(false, OpPing, true, []byte("x")) },
		"interleaved data":       func(r *raw) { r.send(false, OpText, true, []byte("a")); r.send(true, OpText, true, []byte("b")) },
		"one-byte close payload": func(r *raw) { r.send(true, OpClose, true, []byte{3}) },
	}
	for name, f := range cases {
		r := dialRaw(t, echoServer(t))
		f(r)
		if op, p := r.read(); op != OpClose || closeCode(p) != CloseProtocol {
			t.Errorf("%s: got op %d code %d", name, op, closeCode(p))
		}
	}
	r := dialRaw(t, echoServer(t))
	r.send(true, OpText, true, []byte{0xff, 0xfe})
	if op, p := r.read(); op != OpClose || closeCode(p) != CloseInvalidData {
		t.Errorf("invalid utf8: op %d code %d", op, closeCode(p))
	}
}

func TestBadHandshakes(t *testing.T) {
	srv := echoServer(t)
	good := func() *http.Request {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		return req
	}
	cases := map[string]struct {
		mod    func(*http.Request)
		status int
	}{
		"post":         {func(r *http.Request) { r.Method = "POST" }, 405},
		"no upgrade":   {func(r *http.Request) { r.Header.Del("Upgrade") }, 426},
		"old version":  {func(r *http.Request) { r.Header.Set("Sec-WebSocket-Version", "8") }, 426},
		"bad key":      {func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "short") }, 400},
		"cross origin": {func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, 403},
	}
	for name, c := range cases {
		req := good()
		c.mod(req)
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.status {
			t.Errorf("%s: %d, want %d", name, resp.StatusCode, c.status)
		}
	}
	req := good()
	req.Header.Set("Origin", srv.URL)
	if !SameOrigin(req) {
		t.Fatal("same origin refused")
	}
}
