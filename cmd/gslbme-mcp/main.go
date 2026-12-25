// Command gslbme-mcp is an MCP server for GSLB.me.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/config"
	"github.com/gslbme/gslbme-mcp/internal/gslbme"
	"github.com/gslbme/gslbme-mcp/internal/httpserver"
	"github.com/gslbme/gslbme-mcp/internal/tools"
)

// version is set when a release is built.
var version = "dev"

const usage = `MCP server for GSLB.me

Usage:
  gslbme-mcp                          talk to one client on stdin and stdout
  gslbme-mcp --http 127.0.0.1:8080    serve clients over HTTP, needs GSLBME_MCP_TOKEN
  gslbme-mcp check                    test the credentials, list the zones, and exit
  gslbme-mcp --version

The configuration comes from environment variables. The required ones are
GSLBME_USERNAME and GSLBME_PASSWORD; docs/configuration.md has all of them.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("gslbme-mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	address := flags.String("http", "", "serve HTTP on this address")
	showVersion := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Fprintf(stdout, "gslbme-mcp %s (%s)\n", version, runtime.Version())
		return nil
	}
	command := flags.Arg(0)
	if flags.NArg() > 1 || (command != "" && command != "check") {
		return fmt.Errorf("unknown arguments %q, see --help", flags.Args())
	}
	c, err := config.Load(getenv)
	if err != nil {
		return err
	}
	// stdout belongs to the protocol.
	log := newLogger(c, stderr)
	client, err := gslbme.New(gslbme.Options{
		BaseURL: c.APIURL, Username: c.Username, Password: c.Password, UserAgent: "gslbme-mcp/" + version,
		Timeout: c.APITimeout, RequestsPerSecond: c.APIRateLimit,
		Observer: func(op string, status int, elapsed time.Duration) {
			log.Debug("API request", "operation", op, "status", status, "elapsed", elapsed.Round(time.Millisecond))
		},
	})
	if err != nil {
		return err
	}
	if command == "check" {
		return check(ctx, c, client, stdout)
	}
	server := tools.NewServer(tools.Options{
		Client: client, Access: c.Access, Zones: c.Zones, MaxTargetLength: c.MaxTargetLength, Version: version, Log: log,
	})
	log.Info("starting", "version", version, "access", c.Access.String(), "zones", c.Zones)
	if *address != "" {
		if c.HTTPToken == "" {
			return errors.New("GSLBME_MCP_TOKEN is required with --http: whoever reaches the server can change your DNS")
		}
		return httpserver.Run(ctx, *address, httpserver.Handler(server, c.HTTPToken, log), log)
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func newLogger(c *config.Config, w io.Writer) *slog.Logger {
	o := &slog.HandlerOptions{Level: c.LogLevel}
	if c.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(w, o))
	}
	return slog.New(slog.NewTextHandler(w, o))
}

func check(ctx context.Context, c *config.Config, client *gslbme.Client, stdout io.Writer) error {
	zones, err := client.StatsOfZones(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The credentials work. Access level: %s\n\nZones:\n", c.Access)
	found := map[string]bool{}
	for _, z := range zones {
		found[z.Zone] = true
		fmt.Fprintf(stdout, "  %s (%d records)\n", z.Zone, z.Records)
	}
	var missing []string
	for _, name := range c.Zones {
		if !found[name] {
			missing = append(missing, name)
		}
	}
	if len(c.Zones) > 0 {
		fmt.Fprintf(stdout, "\nLimited to (GSLBME_ZONES): %s\n", strings.Join(c.Zones, ", "))
	}
	if len(missing) > 0 {
		return fmt.Errorf("zones in GSLBME_ZONES that are not in the account: %s", strings.Join(missing, ", "))
	}
	return nil
}
