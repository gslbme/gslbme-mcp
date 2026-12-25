package httpserver

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const token = "0123456789abcdef0123456789abcdef"

func start(t *testing.T, token string) string {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "ping", Description: "Ping"},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
		})
	s := httptest.NewServer(Handler(server, token, slog.New(slog.DiscardHandler)))
	t.Cleanup(s.Close)
	return s.URL
}

func send(t *testing.T, url string, header map[string]string) (int, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestToken(t *testing.T) {
	url := start(t, token) + "/mcp"
	for name, tc := range map[string]struct {
		header map[string]string
		want   int
	}{
		"none":              {nil, 401},
		"wrong":             {map[string]string{"Authorization": "Bearer " + strings.Repeat("0", 32)}, 401},
		"prefix":            {map[string]string{"Authorization": "Bearer " + token[:31]}, 401},
		"other scheme":      {map[string]string{"Authorization": "Basic " + token}, 401},
		"right":             {map[string]string{"Authorization": "Bearer " + token}, 200},
		"small letters":     {map[string]string{"Authorization": "bearer " + token}, 200},
		"from another site": {map[string]string{"Authorization": "Bearer " + token, "Origin": "https://evil.example"}, 403},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := send(t, url, tc.header)
			if status != tc.want {
				t.Errorf("got %d, want %d: %s", status, tc.want, body)
			}
			if status != 200 && strings.Contains(body, "ping") {
				t.Errorf("the tools leaked: %s", body)
			}
		})
	}
}

func TestEmptyTokenLetsNobodyIn(t *testing.T) {
	if status, _ := send(t, start(t, "")+"/mcp", map[string]string{"Authorization": "Bearer "}); status != 401 {
		t.Errorf("got %d, want 401", status)
	}
}

type withToken struct{}

func (withToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+token)
	return http.DefaultTransport.RoundTrip(r)
}

func TestClient(t *testing.T) {
	ctx := t.Context()
	client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: start(t, token) + "/mcp", HTTPClient: &http.Client{Transport: withToken{}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Content[0].(*mcp.TextContent).Text; got != "pong" {
		t.Errorf("got %q", got)
	}
}

func TestHealthNeedsNoToken(t *testing.T) {
	res, err := http.Get(start(t, token) + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Errorf("got %d", res.StatusCode)
	}
}

func TestRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, "127.0.0.1:0", http.NotFoundHandler(), slog.New(slog.DiscardHandler)) }()
	cancel()
	// Cancelled before or after it listens, it must end.
	if err := <-done; err != nil && !strings.Contains(err.Error(), "cancel") {
		t.Error(err)
	}
}
