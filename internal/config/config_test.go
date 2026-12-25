package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func load(env map[string]string) (*Config, error) {
	return Load(func(k string) string { return env[k] })
}

func with(extra map[string]string) map[string]string {
	env := map[string]string{"GSLBME_USERNAME": "me", "GSLBME_PASSWORD": "secret"}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func TestDefaults(t *testing.T) {
	c, err := load(with(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.APIURL != "https://api.gslb.me/3.0" || c.APITimeout != 30*time.Second || c.APIRateLimit != 10 ||
		c.Access != Write || len(c.Zones) != 0 || c.MaxTargetLength != 63 || c.HTTPToken != "" ||
		c.LogLevel != slog.LevelInfo || c.LogFormat != "text" {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestValues(t *testing.T) {
	c, err := load(with(map[string]string{
		"GSLBME_ACCESS": "READ", "GSLBME_ZONES": " Example.com. ,example.org,", "GSLBME_API_TIMEOUT": "5s",
		"GSLBME_API_RATE_LIMIT": "0", "GSLBME_MAX_TARGET_LENGTH": "255", "LOG_LEVEL": "debug", "LOG_FORMAT": "json",
		"GSLBME_MCP_TOKEN": strings.Repeat("x", 32),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Access != Read || !slices.Equal(c.Zones, []string{"example.com", "example.org"}) || c.APITimeout != 5*time.Second ||
		c.APIRateLimit != 0 || c.MaxTargetLength != 255 || c.LogLevel != slog.LevelDebug || c.LogFormat != "json" {
		t.Errorf("unexpected values: %+v", c)
	}
}

func TestSecretFromFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(file, []byte("from file \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := load(map[string]string{"GSLBME_USERNAME": "me", "GSLBME_PASSWORD_FILE": file})
	if err != nil {
		t.Fatal(err)
	}
	if c.Password != "from file " {
		t.Errorf("got %q, only the line break must be removed", c.Password)
	}
}

func TestMistakes(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"no username":       {map[string]string{"GSLBME_PASSWORD": "x"}, "GSLBME_USERNAME: is required"},
		"password twice":    {with(map[string]string{"GSLBME_PASSWORD_FILE": "/x"}), "not both"},
		"missing file":      {map[string]string{"GSLBME_USERNAME": "me", "GSLBME_PASSWORD_FILE": "/does/not/exist"}, "GSLBME_PASSWORD_FILE"},
		"unknown access":    {with(map[string]string{"GSLBME_ACCESS": "admin"}), "not one of read, write, full"},
		"only a comma":      {with(map[string]string{"GSLBME_ZONES": ","}), "no zone name"},
		"short token":       {with(map[string]string{"GSLBME_MCP_TOKEN": "guessable"}), "too short"},
		"timeout no unit":   {with(map[string]string{"GSLBME_API_TIMEOUT": "30"}), "not a duration"},
		"rate not a number": {with(map[string]string{"GSLBME_API_RATE_LIMIT": "NaN"}), "requests per second"},
		"target length":     {with(map[string]string{"GSLBME_MAX_TARGET_LENGTH": "300"}), "from 16 to 255"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(tc.env)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want an error with %q", err, tc.want)
			}
		})
	}
}

func TestAllMistakesAtOnce(t *testing.T) {
	_, err := load(map[string]string{"GSLBME_ACCESS": "x"})
	for _, want := range []string{"GSLBME_USERNAME", "GSLBME_PASSWORD", "GSLBME_ACCESS"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not mention %s", err, want)
		}
	}
}
