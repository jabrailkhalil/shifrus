package cdp

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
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
)

const (
	wsGUID           = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxWSMessageSize = 64 * 1024 * 1024
)

type WSConn struct {
	conn   net.Conn
	reader *bufio.Reader
	wmu    sync.Mutex
	closed bool
}

func DialWS(rawURL, origin string) (*WSConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse ws url: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return nil, fmt.Errorf("unsupported ws scheme: %s", u.Scheme)
	}
	if strings.ContainsAny(origin, "\r\n") {
		return nil, errors.New("invalid ws origin header")
	}

	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}

	dialer := &net.Dialer{Timeout: 5 * time.Second}
	var conn net.Conn
	if u.Scheme == "wss" {
		conn, err = tls.DialWithDialer(dialer, "tcp", host, &tls.Config{ServerName: u.Hostname()})
	} else {
		conn, err = dialer.Dial("tcp", host)
	}
	if err != nil {
		return nil, fmt.Errorf("dial ws: %w", err)
	}

	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set ws handshake deadline: %w", err)
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		conn.Close()
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	path := u.RequestURI()
	if path == "" {
		path = "/"
	}

	var reqBuf strings.Builder
	fmt.Fprintf(&reqBuf, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&reqBuf, "Host: %s\r\n", u.Host)
	fmt.Fprintf(&reqBuf, "Upgrade: websocket\r\n")
	fmt.Fprintf(&reqBuf, "Connection: Upgrade\r\n")
	if origin != "" {
		fmt.Fprintf(&reqBuf, "Origin: %s\r\n", origin)
	}
	fmt.Fprintf(&reqBuf, "Sec-WebSocket-Key: %s\r\n", wsKey)
	fmt.Fprintf(&reqBuf, "Sec-WebSocket-Version: 13\r\n\r\n")

	if _, err := io.WriteString(conn, reqBuf.String()); err != nil {
		conn.Close()
		return nil, fmt.Errorf("write ws handshake: %w", err)
	}

	br := bufio.NewReader(conn)
	httpReq, _ := http.NewRequest(http.MethodGet, rawURL, nil)
	resp, err := http.ReadResponse(br, httpReq)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("read ws handshake: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return nil, fmt.Errorf("ws handshake failed: status %d", resp.StatusCode)
	}

	expected := computeAccept(wsKey)
	if resp.Header.Get("Sec-WebSocket-Accept") != expected {
		conn.Close()
		return nil, errors.New("ws handshake failed: invalid Sec-WebSocket-Accept")
	}

	if err := conn.SetDeadline(time.Time{}); err != nil {
		conn.Close()
		return nil, fmt.Errorf("clear ws deadline: %w", err)
	}

	return &WSConn{
		conn:   conn,
		reader: br,
	}, nil
}

func computeAccept(key string) string {
	h := sha1.New()
	h.Write([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func (c *WSConn) WriteText(payload []byte) error {
	return c.writeFrame(0x1, payload)
}

func (c *WSConn) writeFrame(opcode byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed {
		return net.ErrClosed
	}

	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	frame := encodeFrame(opcode, payload, true)
	_, err := c.conn.Write(frame)
	return err
}

func encodeFrame(opcode byte, payload []byte, masked bool) []byte {
	length := len(payload)
	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode)

	maskBit := byte(0)
	if masked {
		maskBit = 0x80
	}

	switch {
	case length <= 125:
		header = append(header, maskBit|byte(length))
	case length <= 65535:
		header = append(header, maskBit|126, byte(length>>8), byte(length))
	default:
		header = append(header, maskBit|127)
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(length))
		header = append(header, lenBuf[:]...)
	}

	if !masked {
		out := make([]byte, len(header)+length)
		copy(out, header)
		copy(out[len(header):], payload)
		return out
	}

	var maskKey [4]byte
	_, _ = rand.Read(maskKey[:])
	header = append(header, maskKey[:]...)

	out := make([]byte, len(header)+length)
	copy(out, header)
	for i := 0; i < length; i++ {
		out[len(header)+i] = payload[i] ^ maskKey[i%4]
	}
	return out
}

func readFrame(r *bufio.Reader) (fin bool, opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err = io.ReadFull(r, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = (hdr[0] & 0x80) != 0
	opcode = hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7f)

	switch length {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	if length > maxWSMessageSize {
		return false, 0, nil, errors.New("ws frame too large")
	}

	var maskKey [4]byte
	if masked {
		if _, err = io.ReadFull(r, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}

	payload = make([]byte, length)
	if length > 0 {
		if _, err = io.ReadFull(r, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return fin, opcode, payload, nil
}

// Limit a synchronous command exchange without affecting CDP's event loop.
func (c *WSConn) SetReadDeadline(deadline time.Time) error { return c.conn.SetReadDeadline(deadline) }

func (c *WSConn) ReadText() ([]byte, error) {
	var msgBuf []byte
	inFrag := false

	for {
		fin, opcode, payload, err := readFrame(c.reader)
		if err != nil {
			return nil, err
		}

		switch opcode {
		case 0x9:
			if len(payload) <= 125 {
				_ = c.writeFrame(0xA, payload)
			}
		case 0xA:
			continue
		case 0x8:
			_ = c.Close()
			return nil, io.EOF
		case 0x1, 0x2:
			if fin {
				return payload, nil
			}
			msgBuf = append(msgBuf[:0], payload...)
			inFrag = true
		case 0x0:
			if !inFrag {
				continue
			}
			if len(msgBuf)+len(payload) > maxWSMessageSize {
				return nil, errors.New("ws fragmented message too large")
			}
			msgBuf = append(msgBuf, payload...)
			if fin {
				out := make([]byte, len(msgBuf))
				copy(out, msgBuf)
				msgBuf = nil
				inFrag = false
				return out, nil
			}
		}
	}
}

func (c *WSConn) Close() error {
	c.wmu.Lock()
	if c.closed {
		c.wmu.Unlock()
		return nil
	}
	c.closed = true
	_ = c.conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
	frame := encodeFrame(0x8, nil, true)
	_, _ = c.conn.Write(frame)
	err := c.conn.Close()
	c.wmu.Unlock()
	return err
}
