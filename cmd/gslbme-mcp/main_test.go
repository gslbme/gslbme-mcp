package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/mockapi"
)

// TestMain lets the test binary act as the program, for TestStdio.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_PROGRAM") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func environment(t *testing.T, extra ...string) []string {
	t.Helper()
	api := httptest.NewServer(mockapi.New("demo@example.com", "demo", "example.com"))
	t.Cleanup(api.Close)
	return append([]string{"GSLBME_API_URL=" + api.URL + "/3.0", "GSLBME_USERNAME=demo@example.com", "GSLBME_PASSWORD=demo"}, extra...)
}

func call(env []string, args ...string) (stdout, stderr string, err error) {
	var o, e bytes.Buffer
	err = run(context.Background(), args, func(k string) string {
		v := ""
		for _, s := range env {
			if name, value, _ := strings.Cut(s, "="); name == k {
				v = value
			}
		}
		return v
	}, &o, &e)
	return o.String(), e.String(), err
}

// The real program, a real client, and stdout with nothing but the protocol.
func TestStdio(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), environment(t, "RUN_AS_PROGRAM=1", "LOG_LEVEL=debug")...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_zones"})
	if err != nil {
		t.Fatal(err)
	}
	if text := r.Content[0].(*mcp.TextContent).Text; r.IsError || !strings.Contains(text, "example.com") {
		t.Errorf("got %s", text)
	}
	if err := session.Close(); err != nil {
		t.Errorf("the program did not end cleanly: %v", err)
	}
	if !strings.Contains(stderr.String(), "API request") {
		t.Errorf("no log on stderr: %s", stderr.String())
	}
}

func TestCheck(t *testing.T) {
	out, _, err := call(environment(t, "GSLBME_ACCESS=read"), "check")
	if err != nil || !strings.Contains(out, "example.com") || !strings.Contains(out, "Access level: read") {
		t.Errorf("got %q, %v", out, err)
	}
	if _, _, err = call(environment(t, "GSLBME_ZONES=example.com,typo.example"), "check"); err == nil || !strings.Contains(err.Error(), "typo.example") {
		t.Errorf("a zone that does not exist was not reported: %v", err)
	}
	if _, _, err = call(environment(t, "GSLBME_PASSWORD=wrong"), "check"); err == nil || strings.Contains(err.Error(), "wrong\"") {
		t.Errorf("wrong password: %v", err)
	}
}

func TestArguments(t *testing.T) {
	if out, _, err := call(nil, "--version"); err != nil || !strings.HasPrefix(out, "gslbme-mcp dev") {
		t.Errorf("--version: %q, %v", out, err)
	}
	if _, e, err := call(nil, "--help"); err != nil || !strings.Contains(e, "Usage") {
		t.Errorf("--help: %q, %v", e, err)
	}
	if _, _, err := call(nil, "chekc"); err == nil {
		t.Error("an unknown command was accepted")
	}
	if _, _, err := call(environment(t), "--http", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "GSLBME_MCP_TOKEN") {
		t.Errorf("HTTP without a token: %v", err)
	}
}
