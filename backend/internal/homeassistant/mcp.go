package homeassistant

// Home Assistant's own MCP server (1.97, owner decision of 09.12.2026, in
// step with Kyce for Android 0.28.2): with Settings.Via "mcp" Kyce talks to
// this connection through the integration "Model Context Protocol Server"
// at <url>/api/mcp (Streamable HTTP, the same long-lived token as Bearer)
// instead of the REST tools ha_*. What Kyce sees there is what Home
// Assistant exposes to Assist; the releases of TitanOS do not filter it.
// The address, the certificate fingerprint and "no redirects, no proxy"
// are those of the REST client (newClient). Nothing else of TitanOS uses
// this way: watcher, MQTT, storage and TitanOS's own MCP server stay on
// the REST and WebSocket API.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/mcpclient"
)

// MCPPath is where Home Assistant's MCP server answers.
const MCPPath = "/api/mcp"

// ErrMCPMissing is a Home Assistant without the MCP server: /api/mcp
// answered 404, the integration is not added.
var ErrMCPMissing = errors.New("no MCP server at /api/mcp (404): add the integration \"Model Context Protocol Server\" in Home Assistant or switch back to the API")

// MCPTool is a tool of Home Assistant's MCP server.
type MCPTool = mcpclient.Tool

// MCPStatus is what the check of the MCP way reports.
type MCPStatus struct {
	Server  string `json:"server"`
	Version string `json:"version"`
	Tools   int    `json:"tools"`
}

// How long a list of tools is used before it is asked for again; a failed
// one is tried again sooner. A change of the settings drops it at once.
const (
	mcpListFresh  = 2 * time.Minute
	mcpListFailed = 15 * time.Second
	// mcpCallTimeout bounds one request to the MCP server.
	mcpCallTimeout = 45 * time.Second
)

type mcpState struct {
	client *mcpclient.Client
	tools  []MCPTool
	err    error
	at     time.Time
}

// mcpReset drops the client and the tools; m.mu is held.
func (m *Manager) mcpReset() { m.mcp = mcpState{} }

// mcpClient is the client for the current settings; m.mu must not be held.
func (m *Manager) mcpClient() (*mcpclient.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.settings
	if !s.Enabled || s.URL == "" || s.Token == "" {
		return nil, ErrOff
	}
	if m.mcp.client == nil {
		// The transport of the REST client (fingerprint, no proxy, no
		// redirects) with a time limit of its own: a tool may take longer
		// than a REST call.
		client := *m.client
		client.Timeout = mcpCallTimeout
		m.mcp.client = &mcpclient.Client{URL: s.URL + MCPPath, Token: s.Token, HTTP: &client, ClientName: "TitanOS Kyce"}
	}
	return m.mcp.client, nil
}

// mcpError wraps an error of the MCP way: 404 is the missing integration,
// 401/403 the token, the rest counts as unreachable, as for REST.
func mcpError(err error) error {
	if err == nil || errors.Is(err, ErrOff) {
		return err
	}
	var status *mcpclient.StatusError
	if errors.As(err, &status) {
		switch status.Code {
		case http.StatusNotFound:
			return fmt.Errorf("%w: %w", ErrUnreachable, ErrMCPMissing)
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("%w: %w (%d)", ErrUnreachable, ErrToken, status.Code)
		}
	}
	return fmt.Errorf("%w: %w", ErrUnreachable, err)
}

// MCPTools lists the tools of Home Assistant's MCP server, from a short
// cache.
func (m *Manager) MCPTools(ctx context.Context) ([]MCPTool, error) {
	c, err := m.mcpClient()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	st := m.mcp
	m.mu.Unlock()
	if st.client == c && !st.at.IsZero() {
		fresh := mcpListFresh
		if st.err != nil {
			fresh = mcpListFailed
		}
		if time.Since(st.at) < fresh {
			return st.tools, st.err
		}
	}
	tools, err := c.Tools(ctx)
	err = mcpError(err)
	m.mu.Lock()
	if m.mcp.client == c {
		m.mcp.tools, m.mcp.err, m.mcp.at = tools, err, time.Now()
	}
	m.mu.Unlock()
	return tools, err
}

// MCPCall calls one tool of Home Assistant's MCP server. failed is an
// error the tool itself reported (isError), with its text.
func (m *Manager) MCPCall(ctx context.Context, name string, args json.RawMessage) (text string, failed bool, err error) {
	c, err := m.mcpClient()
	if err != nil {
		return "", false, err
	}
	text, failed, err = c.Call(ctx, name, args)
	if err != nil {
		// The next list is asked for anew: the server may have changed.
		m.mu.Lock()
		if m.mcp.client == c {
			m.mcp.at = time.Time{}
		}
		m.mu.Unlock()
	}
	return text, failed, mcpError(err)
}

// CheckMCP initializes a new session and lists the tools: the check of the
// MCP way ("Verbindung testen").
func (m *Manager) CheckMCP(ctx context.Context) (MCPStatus, error) {
	m.mu.Lock()
	m.mcpReset()
	m.mu.Unlock()
	c, err := m.mcpClient()
	if err != nil {
		return MCPStatus{}, err
	}
	info, err := c.Info(ctx)
	if err != nil {
		return MCPStatus{}, mcpError(err)
	}
	tools, err := m.MCPTools(ctx)
	if err != nil {
		return MCPStatus{}, err
	}
	return MCPStatus{Server: info.Name, Version: info.Version, Tools: len(tools)}, nil
}
