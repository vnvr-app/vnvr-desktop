package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
)

// Client is a minimal JSON-RPC client for the local transport, used by tests
// and command-line tools. The desktop UI has its own client in Rust.
type Client struct {
	conn net.Conn
	// Notifications receives server notifications; it is closed when the
	// connection ends. Unread notifications beyond its buffer are dropped.
	Notifications chan Notification

	mu      sync.Mutex
	nextID  int
	pending map[string]chan Response
	tap     io.Writer
	err     error
	done    chan struct{}
}

// NewClient starts reading from conn. tap, if non-nil, receives every raw
// line read from the server (tests use it to scan responses).
func NewClient(conn net.Conn, tap io.Writer) *Client {
	c := &Client{
		conn:          conn,
		Notifications: make(chan Notification, 64),
		pending:       map[string]chan Response{},
		tap:           tap,
		done:          make(chan struct{}),
	}
	go c.read()
	return c
}

func (c *Client) read() {
	defer close(c.done)
	defer close(c.Notifications)
	r := bufio.NewReaderSize(c.conn, 64<<10)
	for {
		line, err := readLine(r)
		if err != nil {
			c.mu.Lock()
			c.err = err
			for id, ch := range c.pending {
				close(ch)
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}
		if c.tap != nil {
			c.mu.Lock()
			c.tap.Write(append(line, '\n'))
			c.mu.Unlock()
		}
		var probe struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params json.RawMessage  `json:"params"`
		}
		if json.Unmarshal(line, &probe) != nil {
			continue
		}
		if probe.Method != "" && probe.ID == nil {
			select {
			case c.Notifications <- Notification{JSONRPC: "2.0", Method: probe.Method, Params: probe.Params}:
			default:
			}
			continue
		}
		var resp Response
		if json.Unmarshal(line, &resp) != nil {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[string(resp.ID)]
		delete(c.pending, string(resp.ID))
		c.mu.Unlock()
		if ok {
			ch <- resp
		}
	}
}

// Call sends a request and waits for its response. An error response is
// returned as *Error.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.nextID++
	id := strconv.Itoa(c.nextID)
	ch := make(chan Response, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	req := map[string]any{"jsonrpc": "2.0", "id": c.nextIDRaw(id), "method": method}
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if _, err := c.conn.Write(append(b, '\n')); err != nil {
		return err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return errors.New("connection closed")
		}
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, result)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

func (c *Client) nextIDRaw(id string) json.RawMessage { return json.RawMessage(id) }

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }
