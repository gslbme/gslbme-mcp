package tools

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/config"
	"github.com/gslbme/gslbme-mcp/internal/gslbme"
)

// TestLive runs a whole life of a zone against a real API. It creates the zone
// GSLBME_TEST_ZONE, which must not exist yet, and deletes it at the end.
// Nothing else in the account is changed.
func TestLive(t *testing.T) {
	url, zone := os.Getenv("GSLBME_TEST_URL"), os.Getenv("GSLBME_TEST_ZONE")
	if url == "" || zone == "" {
		t.Skip("needs GSLBME_TEST_URL, GSLBME_TEST_ZONE, GSLBME_USERNAME and GSLBME_PASSWORD")
	}
	client, err := gslbme.New(gslbme.Options{
		BaseURL: url, Username: os.Getenv("GSLBME_USERNAME"), Password: os.Getenv("GSLBME_PASSWORD"), Timeout: 30 * time.Second, UserAgent: "gslbme-mcp/test",
	})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(Options{Client: client, Access: config.Full, MaxTargetLength: 63, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	here, there := mcp.NewInMemoryTransports()
	if _, err := server.Connect(t.Context(), there, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), here, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	h := &harness{T: t, session: session}
	step := func(what string, good bool, got any) {
		t.Helper()
		if !good {
			t.Errorf("%s: %v", what, got)
		}
		if testing.Verbose() {
			t.Logf("%s: %v", what, got)
		}
	}
	at := func(v any, path ...any) any {
		t.Helper()
		for _, p := range path {
			switch p := p.(type) {
			case string:
				o, ok := v.(map[string]any)
				if !ok {
					t.Fatalf("no %q in %v", p, v)
				}
				v = o[p]
			case int:
				l, ok := v.([]any)
				if !ok || len(l) <= p {
					t.Fatalf("no entry %d in %v", p, v)
				}
				v = l[p]
			}
		}
		return v
	}

	z := h.ok("create_zone", m("zone", zone, "contact_email", "dns@example.org", "vanity_dns", true))
	// If this fails, the zone may be someone's own: do not delete it.
	defer func() {
		out := h.ok("delete_zone", m("zone", zone, "confirm", zone))
		step("zone deleted", at(out, "deleted_zone") == zone, out)
		if _, err := h.call("get_zone", m("zone", zone)); err == nil || !strings.Contains(err.Error(), "there is no zone") {
			t.Errorf("the zone is still there: %v", err)
		}
	}()
	step("zone created", z["active"] == true && z["vanity_dns"] == true && len(z["name_servers"].([]any)) == 2, z)
	z = h.ok("update_zone", m("zone", zone, "ttl", 1800))
	step("zone changed", z["ttl"] == 1800.0 && z["vanity_dns"] == true && z["contact_email"] == "dns@example.org", z)

	long := strings.Repeat("k=v; 100% + è ", 25)
	r := h.ok("create_records", m("zone", zone, "records", list(
		m("name", "www", "type", "A", "value", "192.0.2.1"), m("name", "www", "type", "AAAA", "value", "2001:db8::1"),
		m("name", "@", "type", "MX", "value", "10 mail.example.net"), m("name", "long", "type", "TXT", "value", long),
		m("name", "blog", "type", "CNAME", "value", "xn--caf-dma.example.net"), m("name", "_sip._tcp", "type", "SRV", "value", "10 5 5060 sip.example.net"),
		m("name", "@", "type", "CAA", "value", "0 issue letsencrypt.org"), m("name", "*.dev", "type", "A", "value", "192.0.2.2"),
	)))
	step("records created", r["published"] == true && len(r["created"].([]any)) == 8, r)
	for i := range 8 {
		step("record has an ID", at(r, "created", i, "id") != nil, at(r, "created", i))
	}
	step("text is intact", at(r, "created", 3, "value") == quoteTXT(strings.TrimSpace(long)), at(r, "created", 3, "value"))
	r = h.ok("update_records", m("zone", zone, "records", list(m("id", at(r, "created", 0, "id"), "ttl", 60), m("id", at(r, "created", 3, "id"), "value", "50% + 1"))))
	step("records changed", r["published"] == true && at(r, "after", 1, "value") == `"50% + 1"`, r)
	r = h.ok("list_records", m("zone", zone, "contains", "192.0.2.1"))
	step("records found", r["matches"] == 1.0 && at(r, "records", 0, "ttl") == 60.0 && r["unpublished_changes"] == false, r)
	r = h.ok("delete_records", m("zone", zone, "ids", list(at(r, "records", 0, "id"))))
	step("record deleted", at(r, "deleted", 0, "value") == "192.0.2.1", r)

	checks := h.ok("list_options", m("kind", "health_checks"))
	step("health checks", true, checks)
	check := at(checks, "health_checks", 0, "id")
	for _, kind := range []string{"alerts", "algorithms", "countries"} {
		step(kind, true, h.ok("list_options", m("kind", kind, "search", "i")))
	}

	fqdn := "app." + zone
	g := h.ok("create_geohost", m("zone", zone, "name", "app", "algorithm", "weighted", "targets", list(
		m("address", "192.0.2.10", "weight", 10, "health_check_ids", list(check)), m("address", "lb.example.net", "weight", 20, "health_check_ids", list(check)))))
	step("geohost created", g["published"] == true && g["unpublished_changes"] == false && len(g["targets"].([]any)) == 2, g)
	step("weights", at(g, "targets", 0, "weight") == 10.0 && at(g, "targets", 1, "weight") == 20.0, g["targets"])
	g = h.ok("update_target", m("geohost", fqdn, "address", "lb.example.net", "active", false))
	step("target changed", at(g, "targets", 1, "weight") == 20.0 && at(g, "targets", 1, "active") == false && at(g, "targets", 1, "health_checks", 0, "id") == check, g["targets"])
	g, err = h.call("update_geohost", m("geohost", fqdn, "algorithm", "priority", "ttl", 30))
	if err != nil && strings.Contains(err.Error(), "did not save") {
		t.Logf("this API has the known fault in changes of geohosts: %v", err)
	} else {
		step("geohost changed", err == nil && g["algorithm"] == "priority" && g["ttl"] == 30.0, []any{g, err})
	}
	d := h.ok("delete_target", m("geohost", fqdn, "address", "192.0.2.10"))
	step("target deleted", len(at(d, "geohost", "targets").([]any)) == 1, d)
	_, err = h.call("create_records", m("zone", zone, "records", list(m("name", "app", "type", "A", "value", "192.0.2.1"))))
	step("record at the name of a geohost", err != nil && strings.Contains(err.Error(), "is a geohost"), err)

	step("zone statistics", true, h.ok("get_zone_statistics", m("zone", zone)))
	step("geohost statistics", true, h.ok("get_geohost_statistics", m("geohost", fqdn)))
	step("overview", true, h.ok("get_traffic_overview", nil))
	step("graphs", true, h.ok("list_graphs", m("geohost", fqdn)))
	step("geohosts", true, h.ok("list_geohosts", nil))
	d = h.ok("delete_geohost", m("geohost", fqdn, "confirm", fqdn))
	step("geohost deleted", at(d, "deleted_geohost", "geohost") == fqdn, d)
}
