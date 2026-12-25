// Package config reads the configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Access says what the tools may do. Each level includes the one before it.
type Access int

// The access levels.
const (
	// Read offers only tools that change nothing.
	Read Access = iota
	// Write adds everything except deleting whole zones and geohosts.
	Write
	// Full adds deleting whole zones and geohosts.
	Full
)

func (a Access) String() string { return [...]string{"read", "write", "full"}[a] }

// Config is the configuration of the server.
type Config struct {
	APIURL       string
	Username     string
	Password     string
	APITimeout   time.Duration
	APIRateLimit float64

	Access          Access
	Zones           []string
	MaxTargetLength int

	// HTTPToken protects the HTTP transport. Empty when only stdio is used.
	HTTPToken string

	LogLevel  slog.Level
	LogFormat string
}

// minTokenLength keeps guessable tokens out.
const minTokenLength = 32

// Load reads the configuration. getenv is os.Getenv outside of tests. All
// mistakes are reported together.
func Load(getenv func(string) string) (*Config, error) {
	r := reader{getenv: getenv}
	c := &Config{
		APIURL:          r.str("GSLBME_API_URL", "https://api.gslb.me/3.0"),
		Username:        r.secret("GSLBME_USERNAME", true),
		Password:        r.secret("GSLBME_PASSWORD", true),
		APITimeout:      r.duration("GSLBME_API_TIMEOUT", 30*time.Second, time.Second),
		APIRateLimit:    r.float("GSLBME_API_RATE_LIMIT", 10),
		Zones:           r.zones("GSLBME_ZONES"),
		MaxTargetLength: int(r.integer("GSLBME_MAX_TARGET_LENGTH", 63, 16, 255)),
		HTTPToken:       r.secret("GSLBME_MCP_TOKEN", false),
		LogFormat:       r.oneOf("LOG_FORMAT", "text", "text", "json"),
	}
	switch r.oneOf("GSLBME_ACCESS", "write", "read", "write", "full") {
	case "read":
		c.Access = Read
	case "full":
		c.Access = Full
	default:
		c.Access = Write
	}
	if c.HTTPToken != "" && len(c.HTTPToken) < minTokenLength {
		r.fail("GSLBME_MCP_TOKEN", fmt.Errorf("is too short, use at least %d random characters, such as the output of: openssl rand -hex 32", minTokenLength))
	}
	if err := c.LogLevel.UnmarshalText([]byte(r.oneOf("LOG_LEVEL", "info", "debug", "info", "warn", "error"))); err != nil {
		r.fail("LOG_LEVEL", err)
	}
	return c, errors.Join(r.errs...)
}

type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) fail(name string, err error) {
	r.errs = append(r.errs, fmt.Errorf("%s: %w", name, err))
}

func (r *reader) str(name, def string) string {
	if v := strings.TrimSpace(r.getenv(name)); v != "" {
		return v
	}
	return def
}

// secret reads NAME, or the file named by NAME_FILE.
func (r *reader) secret(name string, required bool) string {
	v, file := r.getenv(name), r.getenv(name+"_FILE")
	failed := len(r.errs)
	switch {
	case v != "" && file != "":
		r.fail(name, fmt.Errorf("set either %s or %s_FILE, not both", name, name))
	case file != "":
		b, err := os.ReadFile(file) //nolint:gosec // the path is part of the configuration
		if err != nil {
			r.fail(name+"_FILE", err)
			return ""
		}
		v = string(b)
	}
	// Secrets made with "echo" or an editor often end with a line break.
	if v = strings.TrimRight(v, "\r\n"); v == "" && required && len(r.errs) == failed {
		r.fail(name, errors.New("is required"))
	}
	return v
}

func (r *reader) zones(name string) []string {
	var out []string
	for s := range strings.SplitSeq(r.getenv(name), ",") {
		if s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")); s != "" {
			out = append(out, s)
		}
	}
	// "," must not silently mean "all zones".
	if len(out) == 0 && strings.TrimSpace(r.getenv(name)) != "" {
		r.fail(name, errors.New("has no zone name in it"))
	}
	return out
}

func (r *reader) duration(name string, def, low time.Duration) time.Duration {
	s := r.str(name, "")
	if s == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < low {
		r.fail(name, fmt.Errorf("%q is not a duration of at least %s, such as %s", s, low, def))
	}
	return d
}

func (r *reader) integer(name string, def, low, high int64) int64 {
	s := r.str(name, "")
	if s == "" {
		return def
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < low || n > high {
		r.fail(name, fmt.Errorf("%q is not a number from %d to %d", s, low, high))
	}
	return n
}

func (r *reader) float(name string, def float64) float64 {
	s := r.str(name, "")
	if s == "" {
		return def
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || !(n >= 0 && n <= 1000) {
		r.fail(name, fmt.Errorf("%q is not a number of requests per second, from 0 (no limit) to 1000", s))
	}
	return n
}

func (r *reader) oneOf(name, def string, allowed ...string) string {
	s := strings.ToLower(r.str(name, def))
	if !slices.Contains(allowed, s) {
		r.fail(name, fmt.Errorf("%q is not one of %s", s, strings.Join(allowed, ", ")))
		return def
	}
	return s
}
