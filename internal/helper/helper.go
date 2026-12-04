package helper

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

// Client talks to the optional on-device accessibility helper over a
// length-delimited JSON-lines protocol. It is intentionally small: the
// helper only exposes dump/tap/swipe/text/ping.
type Client struct {
	mu      sync.Mutex
	conn    net.Conn
	reader  *bufio.Reader
	timeout time.Duration
}

type response struct {
	OK    bool   `json:"ok"`
	XML   string `json:"xml,omitempty"`
	Error string `json:"error,omitempty"`
}

func Dial(ctx context.Context, address string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, reader: bufio.NewReader(conn), timeout: timeout}, nil
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

func (c *Client) call(ctx context.Context, request map[string]any) (*response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, fmt.Errorf("helper connection is closed")
	}
	deadline := time.Now().Add(c.timeout)
	if value, ok := ctx.Deadline(); ok && value.Before(deadline) {
		deadline = value
	}
	if err := c.conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if _, err := c.conn.Write(append(data, '\n')); err != nil {
		return nil, err
	}
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var reply response
	if err := json.Unmarshal(line, &reply); err != nil {
		return nil, err
	}
	if !reply.OK {
		if reply.Error != "" {
			return nil, fmt.Errorf("helper: %s", reply.Error)
		}
		return nil, fmt.Errorf("helper: operation failed")
	}
	return &reply, nil
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.call(ctx, map[string]any{"action": "ping"})
	return err
}

func (c *Client) Dump(ctx context.Context) ([]byte, error) {
	reply, err := c.call(ctx, map[string]any{"action": "dump"})
	if err != nil {
		return nil, err
	}
	if reply.XML == "" {
		return nil, fmt.Errorf("helper: empty UI tree")
	}
	return []byte(reply.XML), nil
}

func (c *Client) Tap(ctx context.Context, x, y int) error {
	_, err := c.call(ctx, map[string]any{"action": "tap", "x": x, "y": y})
	return err
}

func (c *Client) Swipe(ctx context.Context, x1, y1, x2, y2, durationMS int) error {
	_, err := c.call(ctx, map[string]any{
		"action": "swipe", "x1": x1, "y1": y1, "x2": x2, "y2": y2, "duration_ms": durationMS,
	})
	return err
}

func (c *Client) SetText(ctx context.Context, text string) error {
	_, err := c.call(ctx, map[string]any{"action": "text", "text": text})
	return err
}

func (c *Client) AppendText(ctx context.Context, text string) error {
	_, err := c.call(ctx, map[string]any{"action": "append", "text": text})
	return err
}
