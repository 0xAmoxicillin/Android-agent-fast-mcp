package helper

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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

// OperationError means the helper was reachable and answered, but rejected the
// operation (for example tap on a stale node or append to a password field).
// It must not be treated as a transport failure, or a healthy helper would be
// torn down and put into exponential backoff.
type OperationError struct {
	Message string
}

func (e *OperationError) Error() string {
	if e.Message == "" {
		return "helper: operation failed"
	}
	return "helper: " + e.Message
}

func IsOperationError(err error) bool {
	var operationError *OperationError
	return errors.As(err, &operationError)
}

type response struct {
	OK      bool   `json:"ok"`
	XML     string `json:"xml,omitempty"`
	Image   string `json:"image,omitempty"`
	Package string `json:"package,omitempty"`
	Error   string `json:"error,omitempty"`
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
		return nil, &OperationError{Message: reply.Error}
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
		return nil, &OperationError{Message: "empty UI tree"}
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

func (c *Client) Screenshot(ctx context.Context, maxWidth int) ([]byte, error) {
	reply, err := c.call(ctx, map[string]any{"action": "screenshot", "max_width": maxWidth})
	if err != nil {
		return nil, err
	}
	if reply.Image == "" {
		return nil, &OperationError{Message: "empty screenshot"}
	}
	data, err := base64.StdEncoding.DecodeString(reply.Image)
	if err != nil {
		return nil, &OperationError{Message: "invalid screenshot encoding: " + err.Error()}
	}
	return data, nil
}

func (c *Client) Foreground(ctx context.Context) (string, error) {
	reply, err := c.call(ctx, map[string]any{"action": "foreground"})
	if err != nil {
		return "", err
	}
	if reply.Package == "" {
		return "", &OperationError{Message: "foreground package is empty"}
	}
	return reply.Package, nil
}

func (c *Client) GlobalAction(ctx context.Context, name string) error {
	_, err := c.call(ctx, map[string]any{"action": "global_action", "name": name})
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
