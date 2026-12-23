package pob

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultPort is the port PoB Redux's MCP server listens on unless the user changed it.
const DefaultPort = 7315

// ErrUnavailable is PoB Redux not running, or its MCP server being off or on another port.
var ErrUnavailable = errors.New("PoB Redux is not reachable: open it and turn on its MCP server")

// ToolError is a request PoB Redux understood and refused, such as an item it cannot read.
type ToolError struct{ Message string }

func (e *ToolError) Error() string { return e.Message }

const (
	// The first protocol revision without a session handshake: every request stands alone.
	protocolVersion = "2026-07-28"
	// Opening a build, and the first comparison after it, calculate the whole build.
	callTimeout = 20 * time.Second
	maxBodySize = 4 << 20
)

// Client calls PoB Redux's MCP tools.
type Client struct {
	addr      string
	tokenFile string
	http      *http.Client
}

// NewClient returns a client for the MCP server on port. It reads the server's access token from
// PoB Redux's own config directory on every call, as the token does not exist before the server
// was first turned on.
func NewClient(port uint16) (*Client, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return &Client{
		addr:      net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))),
		tokenFile: filepath.Join(dir, "dev.pobredux.desktop", "mcp-token"),
		http: &http.Client{
			Timeout: callTimeout,
			// No proxy and no redirects: the token must not leave this machine.
			// A client is made for each command, so it must not leave its connection open.
			Transport:     &http.Transport{DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Detected reports whether the MCP server was turned on and is listening. It sends nothing.
func (c *Client) Detected(ctx context.Context) bool {
	if _, err := os.Stat(c.tokenFile); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

type rpcRequest struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      int       `json:"id"`
	Method  string    `json:"method"`
	Params  rpcParams `json:"params"`
}

type rpcParams struct {
	Name      string         `json:"name,omitempty"`
	Arguments map[string]any `json:"arguments,omitzero"`
	Meta      map[string]any `json:"_meta"`
}

type rpcResponse struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Structured jsontext.Value `json:"structuredContent"`
		Tools      []toolInfo     `json:"tools"`
	} `json:"result"`
}

type toolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (c *Client) call(ctx context.Context, tool string, args map[string]any, out any) error {
	r, err := c.request(ctx, "tools/call", tool, args)
	if err != nil {
		return err
	}
	if r.Result.IsError {
		msg := "PoB Redux could not do that"
		if len(r.Result.Content) > 0 {
			msg = r.Result.Content[0].Text
		}
		return &ToolError{Message: msg}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(r.Result.Structured, out); err != nil {
		return fmt.Errorf("PoB Redux sent an unexpected reply: %w", err)
	}
	return nil
}

func (c *Client) request(ctx context.Context, method, tool string, args map[string]any) (*rpcResponse, error) {
	token, err := os.ReadFile(c.tokenFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("read the PoB Redux token: %w", err)
	}
	body, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0", ID: 1, Method: method,
		Params: rpcParams{Name: tool, Arguments: args, Meta: map[string]any{
			"io.modelcontextprotocol/protocolVersion":    protocolVersion,
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "divvy", "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+c.addr+"/mcp", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", protocolVersion)
	req.Header.Set("Mcp-Method", method)
	if tool != "" {
		req.Header.Set("Mcp-Name", tool)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if _, ok := errors.AsType[*net.OpError](err); ok {
			return nil, ErrUnavailable
		}
		return nil, fmt.Errorf("PoB Redux: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return nil, fmt.Errorf("PoB Redux: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PoB Redux answered %s", resp.Status)
	}
	var r rpcResponse
	if err := json.Unmarshal(lastEvent(data), &r); err != nil {
		return nil, fmt.Errorf("PoB Redux sent an unexpected reply: %w", err)
	}
	if r.Error != nil {
		return nil, &ToolError{Message: r.Error.Message}
	}
	return &r, nil
}

func lastEvent(data []byte) []byte {
	// The server may answer with plain JSON or a server-sent event stream, whose last `data:` line
	// with content is the reply.
	last := data
	for line := range bytes.Lines(data) {
		if v, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if v = bytes.TrimSpace(v); len(v) > 0 {
				last = v
			}
		}
	}
	return last
}
