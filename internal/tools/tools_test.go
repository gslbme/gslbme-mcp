package tools

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/config"
	"github.com/gslbme/gslbme-mcp/internal/gslbme"
	"github.com/gslbme/gslbme-mcp/internal/mockapi"
)

// harness is a client connected over the real protocol to a server that uses
// the mock API.
type harness struct {
	*testing.T
	api     *mockapi.Server
	session *mcp.ClientSession
	log     *strings.Builder
}

func start(t *testing.T, access config.Access, zones ...string) *harness {
	t.Helper()
	api := mockapi.New("me@example.org", "s3cret", "example.com", "other.net")
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	client, err := gslbme.New(gslbme.Options{BaseURL: srv.URL + "/3.0", Username: "me@example.org", Password: "s3cret", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	server := NewServer(Options{Client: client, Access: access, Zones: zones, MaxTargetLength: 63, Version: "test", Log: slog.New(slog.NewTextHandler(&log, nil))})
	here, there := mcp.NewInMemoryTransports()
	if _, err := server.Connect(t.Context(), there, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), here, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &harness{t, api, session, &log}
}

func (h *harness) call(tool string, args map[string]any) (map[string]any, error) {
	h.Helper()
	r, err := h.session.CallTool(h.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, err
	}
	text := r.Content[0].(*mcp.TextContent).Text
	if strings.Contains(text, "s3cret") {
		h.Errorf("%s gives away a secret: %s", tool, text)
	}
	if r.IsError {
		return nil, fmt.Errorf("%s", text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		h.Fatalf("%s: %v in %s", tool, err, text)
	}
	return out, nil
}

func (h *harness) ok(tool string, args map[string]any) map[string]any {
	h.Helper()
	out, err := h.call(tool, args)
	if err != nil {
		h.Fatalf("%s: %v", tool, err)
	}
	return out
}

// refused expects an error with the text, and no change in the API.
func (h *harness) refused(tool string, args map[string]any, text string) {
	h.Helper()
	h.api.Writes()
	_, err := h.call(tool, args)
	if err == nil || !strings.Contains(err.Error(), text) {
		h.Errorf("%s %v: expected an error with %q, got %v", tool, args, text, err)
	}
	if w := h.api.Writes(); len(w) > 0 {
		h.Errorf("%s %v: refused, but wrote %v", tool, args, w)
	}
}

func (h *harness) published(zone string, want ...string) {
	h.Helper()
	want = slices.Sorted(slices.Values(want))
	if got := h.api.Published(zone); !slices.Equal(got, want) {
		h.Errorf("published:\n got %q\nwant %q", got, want)
	}
}

// m builds arguments: m("zone", "example.com", "ttl", 60).
func m(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func list(v ...any) []any { return append([]any{}, v...) }

func (h *harness) id(name, rtype string) string {
	h.Helper()
	r := h.ok("list_records", m("zone", "example.com", "name", name, "type", rtype))["records"].([]any)
	if len(r) != 1 {
		h.Fatalf("%d records %s %s", len(r), name, rtype)
	}
	return r[0].(map[string]any)["id"].(string)
}

func TestToolsPerAccessLevel(t *testing.T) {
	names := map[config.Access][]string{}
	for _, a := range []config.Access{config.Read, config.Write, config.Full} {
		r, err := start(t, a).session.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range r.Tools {
			names[a] = append(names[a], tool.Name)
			if a == config.Read && !tool.Annotations.ReadOnlyHint {
				t.Errorf("%s is offered in read mode but changes something", tool.Name)
			}
			schema, _ := json.Marshal(tool.InputSchema)
			if strings.Contains(string(schema), `"null"`) {
				t.Errorf("%s: null in the schema: %s", tool.Name, schema)
			}
		}
	}
	if len(names[config.Read]) != 11 || len(names[config.Write]) != 23 || len(names[config.Full]) != 25 {
		t.Errorf("tools: %d read, %d write, %d full", len(names[config.Read]), len(names[config.Write]), len(names[config.Full]))
	}
	for _, name := range []string{"delete_zone", "delete_geohost"} {
		if slices.Contains(names[config.Write], name) || !slices.Contains(names[config.Full], name) {
			t.Errorf("%s must need full access", name)
		}
	}
	// Not listed is also not callable.
	h := start(t, config.Read)
	h.refused("create_records", m("zone", "example.com", "records", list(m("name", "a", "type", "A", "value", "192.0.2.1"))), "unknown tool")
}

func TestRecords(t *testing.T) {
	h := start(t, config.Write)
	out := h.ok("create_records", m("zone", "Example.com.", "records", list(
		m("name", "www.example.com", "type", "a", "value", "192.0.2.1"),
		m("name", "@", "type", "MX", "value", "10 mail.example.net", "ttl", 600),
		m("name", "blog", "type", "CNAME", "value", "pages.example.net"),
		m("name", "local", "type", "CNAME", "value", "www"),
		m("name", "@", "type", "TXT", "value", "v=spf1 a+b=100% -all"),
	)))
	if out["published"] != true || len(out["created"].([]any)) != 5 || out["created"].([]any)[0].(map[string]any)["id"] == nil {
		t.Errorf("result: %v", out)
	}
	want := []string{
		"www A 192.0.2.1 300", "@ MX 10 mail.example.net. 600", "blog CNAME pages.example.net. 300", "local CNAME www 300",
		`@ TXT "v=spf1 a+b=100% -all" 300`,
	}
	h.published("example.com", want...)

	// Optional fields can be null.
	h.ok("list_records", m("zone", "example.com", "name", nil, "limit", nil))

	// The same again changes nothing, also in another spelling.
	h.api.Writes()
	out = h.ok("create_records", m("zone", "example.com", "records", list(
		m("name", "WWW", "type", "A", "value", "192.0.2.1"), m("name", "blog", "type", "CNAME", "value", "Pages.Example.net."))))
	if len(out["already_there"].([]any)) != 2 || len(h.api.Writes()) != 0 {
		t.Errorf("repeated: %v", out)
	}

	out = h.ok("update_records", m("zone", "example.com", "records", list(m("id", h.id("www", "A"), "value", "192.0.2.2"))))
	if before := out["before"].([]any)[0].(map[string]any); before["value"] != "192.0.2.1" || before["ttl"] != 300.0 {
		t.Errorf("before: %v", before)
	}
	h.published("example.com", append(want[1:], "www A 192.0.2.2 300")...)

	out = h.ok("delete_records", m("zone", "example.com", "ids", list(h.id("blog", "CNAME"), h.id("local", "CNAME"))))
	if d := out["deleted"].([]any); len(d) != 2 || d[1].(map[string]any)["resolves_to"] != "www.example.com" {
		t.Errorf("deleted: %v", out)
	}
	h.published("example.com", want[1], want[4], "www A 192.0.2.2 300")
	if log := h.log.String(); strings.Count(log, "tool call") != 4 || !strings.Contains(log, "192.0.2.2") {
		t.Errorf("audit log:\n%s", log)
	}
}

func TestRecordsRefused(t *testing.T) {
	h := start(t, config.Write)
	h.ok("create_geohost", m("zone", "example.com", "name", "app"))
	h.ok("create_records", m("zone", "example.com", "records", list(
		m("name", "www", "type", "A", "value", "192.0.2.1"), m("name", "blog", "type", "CNAME", "value", "x.example.net"))))
	h.api.AddForward("example.com", "old")
	one := func(name, rtype, value string) map[string]any {
		return m("zone", "example.com", "records", list(m("name", name, "type", rtype, "value", value)))
	}
	for _, c := range []struct {
		args map[string]any
		text string
	}{
		{one("a", "A", "2001:db8::1"), "not an address"},
		{one("a", "PTR", "x.example.net"), "not supported"},
		{one("a", "CNAME", strings.Repeat("a", 60)+".example.net"), "a geohost with this hostname as target accepts 128"},
		{one("a", "CNAME", "192.0.2.1"), "is an IP address"},
		{one("@", "CNAME", "x.example.net"), "use the type ALIAS"},
		{one("www", "CNAME", "x.example.net"), "next to other records"},
		{one("blog", "TXT", "x"), "next to other records"},
		{one("blog", "CNAME", "y.example.net"), "only one CNAME"},
		{one("app", "A", "192.0.2.1"), "is a geohost"},
		{one("old", "A", "192.0.2.1"), "is a URL forward"},
		{one("xn--caf-dma", "A", "192.0.2.1"), "internationalized"},
		{one("a", "MX", "mail.example.net"), "priority host"},
		{one("a", "TXT", "a\nb"), "line breaks"},
		{m("zone", "example.com", "records", list(m("name", "a", "type", "A", "value", "192.0.2.1", "ttl", 5))), "between 30 and 86400"},
		{m("zone", "example.com", "records", list(m("name", "good", "type", "A", "value", "192.0.2.1"), m("name", "bad", "type", "A", "value", "x"))), "nothing was created"},
		{m("zone", "example.com", "records", list(m("name", "a", "type", "A", "value", "192.0.2.1", "priority", 5))), "priority"},
		{m("zone", "example.com", "records", list()), "is empty"},
		{m("zone", "missing.org", "records", list(m("name", "a", "type", "A", "value", "192.0.2.1"))), "there is no zone"},
	} {
		h.refused("create_records", c.args, c.text)
	}
	h.refused("update_records", m("zone", "example.com", "records", list(m("id", "99999", "ttl", 60))), "no record with ID")
	h.refused("update_records", m("zone", "example.com", "records", list(m("id", h.id("www", "A"), "name", "blog"))), "next to other records")
	ns := h.ok("list_records", m("zone", "example.com", "type", "NS"))["records"].([]any)[0].(map[string]any)["id"]
	h.refused("delete_records", m("zone", "example.com", "ids", list(ns)), "managed by GSLB.me")
	h.refused("delete_records", m("zone", "example.com", "ids", list(h.id("www", "A"), "99999")), "nothing was deleted")
}

// Publishing covers everything that is pending, so the changes of other people
// must not go live by accident.
func TestPendingChangesOfOthers(t *testing.T) {
	h := start(t, config.Write)
	add := func(name string, publish bool) map[string]any {
		return h.ok("create_records", m("zone", "example.com", "publish", publish, "records", list(m("name", name, "type", "A", "value", "192.0.2.1"))))
	}
	if out := add("draft", false); out["published"] != false || !strings.Contains(out["note"].(string), "commit_zone") {
		t.Errorf("draft: %v", out)
	}
	if out := add("mine", true); out["published"] != false || !strings.Contains(out["note"].(string), "ask the user") {
		t.Errorf("second change: %v", out)
	}
	h.published("example.com")
	h.refused("update_zone", m("zone", "example.com", "ttl", 60), "unpublished record changes")
	h.ok("commit_zone", m("zone", "example.com"))
	h.published("example.com", "draft A 192.0.2.1 300", "mine A 192.0.2.1 300")
}

func TestZones(t *testing.T) {
	h := start(t, config.Full)
	z := h.ok("create_zone", m("zone", "New.org", "contact_email", "dns@new.org", "vanity_dns", true))
	if z["zone"] != "new.org" || z["active"] != true || z["ttl"] != 3600.0 || z["name_servers"].([]any)[0] != "ns1.new.org" {
		t.Errorf("created: %v", z)
	}
	// The API resets what a request leaves out; the tool must not.
	z = h.ok("update_zone", m("zone", "new.org", "ttl", 7200))
	if z["ttl"] != 7200.0 || z["vanity_dns"] != true || z["contact_email"] != "dns@new.org" || z["active"] != true {
		t.Errorf("updated: %v", z)
	}
	h.refused("create_zone", m("zone", "nodot", "contact_email", "a@b.org"), "not a valid zone name")
	h.refused("create_zone", m("zone", "a.org", "contact_email", "me"), "not an e-mail address")
	h.refused("update_zone", m("zone", "new.org"), "nothing to change")
	h.refused("delete_zone", m("zone", "new.org", "confirm", "yes"), "Ask the user")
	h.ok("delete_zone", m("zone", "new.org", "confirm", "new.org"))
	if got := h.ok("list_zones", nil)["zones"].([]any); len(got) != 2 {
		t.Errorf("zones: %v", got)
	}
}

func TestGeohostLifecycle(t *testing.T) {
	h := start(t, config.Full)
	g := h.ok("create_geohost", m("zone", "example.com", "name", "www.example.com", "algorithm", "weighted", "alert_ids", list("3"), "targets", list(
		m("address", "192.0.2.1", "weight", 10, "health_check_ids", list("1", "2")),
		m("address", "lb.example.net", "weight", 20, "health_check_ids", list("1")))))
	if g["published"] != true || g["unpublished_changes"] != false || g["algorithm"] != "weighted" {
		t.Errorf("created: %v", g)
	}
	// The API reports running totals of the weights, 10 and 30.
	target := func(g map[string]any, i int) map[string]any { return g["targets"].([]any)[i].(map[string]any) }
	if target(g, 0)["weight"] != 10.0 || target(g, 1)["weight"] != 20.0 || target(g, 0)["required_checks"] != 2.0 {
		t.Errorf("targets: %v", g["targets"])
	}

	// A change of something else must not write the wrong weight back.
	g = h.ok("update_target", m("geohost", "www.example.com", "address", "lb.example.net", "active", false))
	if target(g, 1)["weight"] != 20.0 || target(g, 1)["active"] != false {
		t.Errorf("updated target: %v", g["targets"])
	}
	g = h.ok("update_target", m("geohost", "www.example.com", "address", "192.0.2.1", "health_check_ids", list("4"), "new_address", "192.0.2.9"))
	if target(g, 0)["address"] != "192.0.2.9" || target(g, 0)["required_checks"] != 1.0 {
		t.Errorf("updated target: %v", g["targets"])
	}

	g = h.ok("update_geohost", m("geohost", "www.example.com", "ttl", 30, "cdn_offload", m("cname", "cdn.example.net", "percentage", 50)))
	if g["ttl"] != 30.0 || g["algorithm"] != "weighted" || len(g["alerts"].([]any)) != 1 || g["cdn_offload"].(map[string]any)["percentage"] != 50.0 {
		t.Errorf("updated: %v", g)
	}
	g = h.ok("update_geohost", m("geohost", "www.example.com", "disable_cdn_offload", true, "alert_ids", list()))
	if g["cdn_offload"] != nil || len(g["alerts"].([]any)) != 0 {
		t.Errorf("CDN and alerts off: %v", g)
	}

	h.ok("add_target", m("geohost", "www.example.com", "address", "192.0.2.3", "health_check_ids", list("1"), "publish", false))
	out := h.ok("delete_target", m("geohost", "www.example.com", "address", "192.0.2.3"))
	if now := out["geohost"].(map[string]any); now["published"] != false || now["unpublished_changes"] != true || len(now["targets"].([]any)) != 2 {
		t.Errorf("deleted target: %v", out)
	}
	h.ok("commit_geohost", m("geohost", "www.example.com"))

	h.api.EditGeohost("www.example.com", func(g *mockapi.Geohost) { g.GeoRules = 1 })
	rule := h.ok("get_geohost", m("geohost", "www.example.com"))["georouting_rules"].([]any)[0].(map[string]any)
	if rule["countries"].([]any)[0] != "IT" || rule["targets"].(map[string]any)["192.0.2.9"] != "primary" {
		t.Errorf("rule: %v", rule)
	}

	h.refused("delete_geohost", m("geohost", "www.example.com", "confirm", ""), "Ask the user")
	h.ok("delete_geohost", m("geohost", "www.example.com", "confirm", "www.example.com"))
	if got := h.ok("list_geohosts", nil)["geohosts"].([]any); len(got) != 0 {
		t.Errorf("geohosts: %v", got)
	}
}

func TestGeohostsRefused(t *testing.T) {
	h := start(t, config.Write)
	h.ok("create_records", m("zone", "example.com", "records", list(m("name", "www", "type", "A", "value", "192.0.2.1"))))
	h.ok("create_geohost", m("zone", "example.com", "name", "app", "targets", list(m("address", "192.0.2.1", "health_check_ids", list("1")))))
	h.refused("create_geohost", m("zone", "example.com", "name", "www"), "has records")
	h.refused("create_geohost", m("zone", "example.com", "name", "app"), "exists already")
	h.refused("create_geohost", m("zone", "example.com", "name", "example.com"), "cannot be geohosts")
	h.refused("create_geohost", m("zone", "example.com", "name", "x", "algorithm", "random"), "random")
	h.refused("create_geohost", m("zone", "example.com", "name", "x", "alert_ids", list("77")), "no alert with ID")
	h.refused("create_geohost", m("zone", "example.com", "name", "x", "targets", list(m("address", "192.0.2.1", "health_check_ids", list("77")))), "no health check with ID")
	h.refused("add_target", m("geohost", "app.example.com", "address", "2001:db8::1", "health_check_ids", list("1")), "IPv6")
	h.refused("add_target", m("geohost", "app.example.com", "address", "192.0.2.2"), "health_check_ids")
	h.refused("add_target", m("geohost", "app.example.com", "address", "192.0.2.1", "health_check_ids", list("1")), "already")
	h.refused("add_target", m("geohost", "app.example.com", "address", "192.0.2.2", "health_check_ids", list("1"), "required_checks", 2), "never be up")
	h.refused("update_target", m("geohost", "app.example.com", "address", "192.0.2.7", "weight", 2), "its targets are: 192.0.2.1")
	h.refused("update_target", m("geohost", "app.example.com", "address", "192.0.2.1", "weight", 1), "nothing to change")
	h.refused("update_geohost", m("geohost", "app.example.com", "ttl", 1), "between 15")
	h.refused("get_geohost", m("geohost", "www.example.com"), "there is no geohost")
}

// The API can say "Done" when nothing was done.
func TestFalseSuccess(t *testing.T) {
	h := start(t, config.Write)
	h.ok("create_geohost", m("zone", "example.com", "name", "app"))
	h.api.IgnoreGeohostChanges = true
	if _, err := h.call("update_geohost", m("geohost", "app.example.com", "ttl", 30)); err == nil || !strings.Contains(err.Error(), "did not save") {
		t.Errorf("ignored change: %v", err)
	}
	h.api.IgnoreGeohostChanges, h.api.BrokerDown = false, true
	if _, err := h.call("update_geohost", m("geohost", "app.example.com", "ttl", 30)); err == nil || !strings.Contains(err.Error(), "could not be published") {
		t.Errorf("ignored commit: %v", err)
	}
}

func TestFailures(t *testing.T) {
	h := start(t, config.Write)
	record := m("zone", "example.com", "records", list(m("name", "a", "type", "A", "value", "192.0.2.1")))
	fail := func(prefix string, status int) {
		h.api.FailWith(func(method, path string) int {
			if strings.HasPrefix(method+" "+path, prefix) {
				return status
			}
			return 0
		})
	}
	expect := func(text string, args map[string]any, tool string) {
		t.Helper()
		if _, err := h.call(tool, args); err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("expected %q, got %v", text, err)
		}
	}
	fail("POST /record", http.StatusBadGateway)
	expect("not known if the change was saved", record, "create_records")
	fail("POST /commit", http.StatusBadGateway)
	expect("Do not repeat the change, call commit_zone", record, "create_records")
	h.published("example.com")
	fail("POST /target", http.StatusBadGateway)
	expect("created with 0 of 1 targets and is not published", m("zone", "example.com", "name", "app", "targets", list(m("address", "192.0.2.1", "health_check_ids", list("1")))), "create_geohost")
	fail("GET /statistics", http.StatusServiceUnavailable)
	expect("temporarily unavailable", m(), "get_traffic_overview")
	h.api.FailWith(nil)
	h.api.MaxRecords = 1
	expect("limit of the GSLB.me plan", m("zone", "example.com", "records", list(m("name", "b", "type", "A", "value", "192.0.2.1"))), "create_records")
}

func TestZoneLimit(t *testing.T) {
	h := start(t, config.Full, "example.com")
	h.ok("create_geohost", m("zone", "example.com", "name", "app"))
	record := list(m("name", "a", "type", "A", "value", "192.0.2.1"))
	for tool, args := range map[string]map[string]any{
		"get_zone": m("zone", "other.net"), "list_records": m("zone", "other.net"), "create_records": m("zone", "other.net", "records", record),
		"create_zone": m("zone", "new.org", "contact_email", "a@b.org"), "delete_zone": m("zone", "other.net", "confirm", "other.net"),
		"get_zone_statistics": m("zone", "other.net"), "list_geohosts": m("zone", "other.net"), "create_geohost": m("zone", "other.net", "name", "a"),
		"get_geohost": m("geohost", "a.other.net"), "get_geohost_statistics": m("geohost", "a.other.net"), "list_graphs": m("geohost", "a.other.net"),
		"commit_zone": m("zone", "other.net"), "update_zone": m("zone", "other.net", "ttl", 60),
	} {
		h.refused(tool, args, "GSLBME_ZONES")
	}
	for _, tool := range []string{"list_zones", "list_geohosts", "get_traffic_overview"} {
		b, _ := json.Marshal(h.ok(tool, nil))
		if strings.Contains(string(b), "other.net") || !strings.Contains(string(b), "example.com") {
			t.Errorf("%s: %s", tool, b)
		}
	}
}

func TestStatisticsAndOptions(t *testing.T) {
	h := start(t, config.Read)
	z := h.ok("get_zone_statistics", m("zone", "example.com", "top", 1))
	names := z["names"].(map[string]any)
	if z["total_requests"] != 30.0 || names["total"] != 2.0 || len(names["top"].([]any)) != 1 || names["top"].([]any)[0].(map[string]any)["total_requests"] != 20.0 {
		t.Errorf("zone: %v", z)
	}
	h.refused("get_zone_statistics", m("zone", "example.com", "top", 9999), "between 1 and 500")
	h.refused("get_zone_statistics", m("zone", "missing.org"), "there is no zone")

	// Secrets in health checks and alerts are caught by call().
	c := h.ok("list_options", m("kind", "health_checks", "search", "443"))["health_checks"].([]any)
	if s := c[0].(map[string]any)["settings"].(map[string]any); len(c) != 1 || s["port"] != "80" || s["uri"] != "/up?..." || len(s) != 2 {
		t.Errorf("health checks: %v", c)
	}
	h.ok("list_options", m("kind", "alerts"))
	if a := h.ok("list_options", m("kind", "algorithms"))["algorithms"].([]any); len(a) != len(algorithms) {
		t.Errorf("algorithms: %v", a)
	}
	if c := h.ok("list_options", m("kind", "countries", "search", "ita"))["countries"].(map[string]any); c["IT"] != "Italy" || len(c) != 1 {
		t.Errorf("countries: %v", c)
	}

	w := start(t, config.Write)
	w.ok("create_geohost", m("zone", "example.com", "name", "app", "targets", list(m("address", "192.0.2.1", "health_check_ids", list("1")))))
	g := w.ok("get_geohost_statistics", m("geohost", "app.example.com"))
	if top := g["countries"].(map[string]any)["top"].([]any)[0].(map[string]any); g["total_requests"] != 5e9 || top["name"] != "Italy" || top["percent"] != 80.0 {
		t.Errorf("geohost: %v", g)
	}
	if v := w.ok("list_graphs", m("geohost", "app.example.com"))["graphs"].([]any); v[0].(map[string]any)["id"] != "7" {
		t.Errorf("graphs: %v", v)
	}
	r, err := w.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_graph", Arguments: m("geohost", "app.example.com", "graph_id", "7")})
	if err != nil || r.IsError || len(r.Content) != 2 || r.Content[1].(*mcp.ImageContent).MIMEType != "image/png" {
		t.Errorf("graph: %v %v", r, err)
	}
}

// Models send several calls at once.
func TestParallelChanges(t *testing.T) {
	h := start(t, config.Write)
	done := make(chan error)
	for i := range 10 {
		go func() {
			out, err := h.call("create_records", m("zone", "example.com", "records", list(m("name", fmt.Sprintf("n%d", i), "type", "A", "value", "192.0.2.1"))))
			if err == nil && out["published"] != true {
				err = fmt.Errorf("not published: %v", out)
			}
			done <- err
		}()
	}
	for range 10 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if n := len(h.api.Published("example.com")); n != 10 {
		t.Errorf("%d records are live", n)
	}
}

func TestQuoteTXT(t *testing.T) {
	for in, want := range map[string]string{
		`a`:                            `"a"`,
		`say "hi" \`:                   `"say \"hi\" \\"`,
		`"done"`:                       `"done"`,
		strings.Repeat("x", 300):       `"` + strings.Repeat("x", 255) + `" "` + strings.Repeat("x", 45) + `"`,
		strings.Repeat("è", 200):       `"` + strings.Repeat("è", 127) + `" "` + strings.Repeat("è", 73) + `"`,
		"a" + strings.Repeat(`"`, 150): `"a` + strings.Repeat(`\"`, 127) + `" "` + strings.Repeat(`\"`, 23) + `"`,
	} {
		if got := quoteTXT(in); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
}

// A tool that is missing looks like a defect, unless the assistant can say why.
func TestInstructionsExplainMissingTools(t *testing.T) {
	for access, want := range map[config.Access]string{
		config.Read: "GSLBME_ACCESS=write", config.Write: "GSLBME_ACCESS=full", config.Full: "",
	} {
		text := start(t, access).session.InitializeResult().Instructions
		if want == "" && strings.Contains(text, "GSLBME_ACCESS") || !strings.Contains(text, want) {
			t.Errorf("%s: %s", access, text)
		}
	}
}
