package nod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// client speaks Nod's API on 127.0.0.1 with the account's access token, as
// the app proxy does for the account. Nod lets only its public origin in,
// so every request names that host. These routes are not documented by
// Nod; scripts/nod/probe.py checks each of them before a version is
// taken over.
type client struct {
	port  int
	host  string
	token string
}

func (c client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, _ := json.Marshal(in)
		body = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+strconv.Itoa(c.port)+path, body)
	if err != nil {
		return err
	}
	req.Host = c.host
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		var e struct{ Error string }
		_ = json.Unmarshal(data, &e)
		return fmt.Errorf("nod %s %s: %d %s", method, path, res.StatusCode, e.Error)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// healthy waits until Nod answers with its database.
func (c client) healthy(ctx context.Context, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	var err error
	for time.Now().Before(deadline) {
		if err = c.call(ctx, http.MethodGet, "/api/health", nil, nil); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return err
}

// addModel adds a model server with the OpenAI API and selects model on
// it when the server offers it.
func (c client) addModel(ctx context.Context, base, model string) error {
	var view struct {
		Connections []struct {
			ID     string `json:"id"`
			URL    string `json:"url"`
			Models []struct {
				ID      string   `json:"id"`
				Efforts []string `json:"efforts"`
			} `json:"models"`
		} `json:"connections"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/models/endpoints", map[string]string{"url": strings.TrimSuffix(base, "/") + "/v1"}, &view); err != nil {
		return err
	}
	if model == "" {
		return nil
	}
	for _, conn := range view.Connections {
		for _, m := range conn.Models {
			if m.ID == model {
				effort := "off"
				if len(m.Efforts) > 0 {
					effort = m.Efforts[0]
				}
				for _, e := range m.Efforts {
					if e == "medium" {
						effort = e
					}
				}
				return c.call(ctx, http.MethodPut, "/api/models/selection", map[string]string{"connectionId": conn.ID, "modelId": model, "effort": effort}, nil)
			}
		}
	}
	return nil
}

// connectMCP connects TitanOS's MCP server with a token of the account;
// a connection to the same address made before (an older token, after a
// change of the password) is taken away first, so that there is one.
func (c client) connectMCP(ctx context.Context, endpoint, token, account string) error {
	var apps []struct {
		Slug         string `json:"slug"`
		ConnectionID string `json:"connectionId"`
		AccessPaths  []struct {
			Endpoint string `json:"endpoint"`
		} `json:"accessPaths"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/apps", nil, &apps); err != nil {
		return err
	}
	for _, a := range apps {
		for _, p := range a.AccessPaths {
			if p.Endpoint == endpoint && a.ConnectionID != "" {
				if err := c.call(ctx, http.MethodPost, "/api/apps/"+a.Slug+"/accounts/"+a.ConnectionID+"/disconnect", map[string]string{}, nil); err != nil {
					return err
				}
				break
			}
		}
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/apps/mcp", map[string]string{"name": "TitanOS", "endpoint": endpoint, "auth": "bearer"}, &made); err != nil {
		return err
	}
	if made.ID == "" {
		return fmt.Errorf("nod: no connection id")
	}
	return c.call(ctx, http.MethodPost, "/api/apps/discovery/"+made.ID+"/complete", map[string]string{"token": token, "accountName": account}, nil)
}
