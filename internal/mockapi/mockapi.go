// Package mockapi is an in-memory stand-in for the parts of the GSLB.me REST
// API v3.0 that this project uses. It exists for tests and for trying the
// webhook without an account, and copies the behaviour that a client has to
// cope with: the JSON notation, the validation rules and the separate commit.
package mockapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Record is a stored record.
type Record struct {
	ID, Name, Type, Value string
	TTL                   int
	ReadOnly              bool
}

// Target is a stored geohost target.
type Target struct {
	Address, Alias                             string
	Active                                     bool
	Priority, Weight, Schedule, RequiredChecks int
	Checks                                     []string
}

// Geohost is a stored geohost.
type Geohost struct {
	Name, Algorithm, CDNCname string
	Active, CDNOffload        bool
	NeedsCommit               bool
	TTL, Replies              int
	Targets                   []Target
	CDNMinimum, CDNPercent    int
	Alerts                    []string
	GeoRules                  int
}

type zone struct {
	contact     string
	active      bool
	ttl         int
	vanity      bool
	needsCommit bool
	records     []Record
	geohosts    []*Geohost
	forwards    []string
	live        []Record
}

// Server is an http.Handler. Create it with New.
type Server struct {
	// Username and Password are the accepted credentials.
	Username, Password string
	// MaxRecords and MaxGeohosts are plan limits; 0 means no limit.
	MaxRecords, MaxGeohosts int
	// IgnoreGeohostChanges answers "Done" to a change of a geohost without
	// saving it, like API versions from before the fix of December 2026.
	IgnoreGeohostChanges bool
	// BrokerDown makes commits of geohosts answer "Done" without effect.
	BrokerDown bool
	// Log receives one line per request.
	Log func(string)

	mu      sync.Mutex
	nextID  int
	zones   map[string]*zone
	checks  []string
	fail    func(method, path string) int
	history []string
}

// New returns a server with empty zones and four health checks, with IDs 1 to
// 4: "TCP 80", "TCP 443", "HTTPS healthz" and "Always UP".
func New(username, password string, zones ...string) *Server {
	s := &Server{
		Username: username, Password: password, zones: map[string]*zone{},
		checks: []string{"TCP 80", "TCP 443", "HTTPS healthz", "Always UP"},
	}
	for _, name := range zones {
		z := &zone{contact: "dns@" + name, active: true, ttl: 3600}
		s.zones[name] = z
		s.nameServers(name, z)
		z.live = slices.Clone(z.records)
	}
	return s
}

// nameServers writes the records that belong to GSLB.me again, with new IDs,
// as the API does at every change of the settings.
func (s *Server) nameServers(name string, z *zone) {
	z.records = slices.DeleteFunc(z.records, func(r Record) bool { return r.ReadOnly })
	hosts := []string{"ns1.gslb.me.", "ns2.gslb.me."}
	if z.vanity {
		hosts = []string{"ns1." + name + ".", "ns2." + name + "."}
	}
	for _, ns := range hosts {
		z.records = append(z.records, Record{ID: s.id(), Name: "@", Type: "NS", Value: ns, TTL: 86400, ReadOnly: true})
	}
}

func (s *Server) id() string {
	s.nextID++
	return strconv.Itoa(s.nextID)
}

// AddRecord stores a record without any check, as if made in the console.
func (s *Server) AddRecord(zoneName string, r Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.ID = s.id()
	s.zones[zoneName].records = append(s.zones[zoneName].records, r)
}

// AddForward stores a URL forward.
func (s *Server) AddForward(zoneName, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.zones[zoneName].forwards = append(s.zones[zoneName].forwards, name)
}

// EditGeohost changes a geohost as if in the console.
func (s *Server) EditGeohost(fqdn string, f func(*Geohost)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, g := s.geohost(fqdn); g != nil {
		f(g)
	}
}

// Published returns the records that the name servers would answer with, as
// "name type value ttl".
func (s *Server) Published(zoneName string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.zones[zoneName].live {
		if !r.ReadOnly {
			out = append(out, fmt.Sprintf("%s %s %s %d", r.Name, r.Type, r.Value, r.TTL))
		}
	}
	slices.Sort(out)
	return out
}

// FailWith installs a function that can make requests fail: it returns the
// HTTP status to send, or 0 to handle the request normally.
func (s *Server) FailWith(f func(method, path string) int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = f
}

// Writes returns the requests other than GET since the last call.
func (s *Server) Writes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.history
	s.history = nil
	return h
}

type apiError struct {
	status, code int
	message      string
}

func (e *apiError) Error() string { return e.message }

func bad(format string, a ...any) error { return &apiError{400, 3, fmt.Sprintf(format, a...)} }
func notFound(what string) error        { return &apiError{404, 2, what + " not found"} }
func forbidden(msg string) error        { return &apiError{403, 6, msg} }

type object map[string]any

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if user, pass, _ := r.BasicAuth(); user != s.Username || pass != s.Password {
		http.Error(w, "badauth", http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	s.mu.Lock()
	defer s.mu.Unlock()
	// A path prefix such as /3.0 is optional.
	p := strings.TrimPrefix(r.URL.EscapedPath(), "/3.0")
	if r.Method != http.MethodGet {
		s.history = append(s.history, r.Method+" "+p)
	}
	status := 0
	if s.fail != nil {
		status = s.fail(r.Method, p)
	}
	var out object
	var err error
	if status != 0 {
		err = &apiError{status, 4, "Internal error"}
	} else {
		out, err = s.route(r.Method, strings.Split(strings.Trim(p, "/"), "/"), body)
	}
	if err != nil {
		e, ok := errors.AsType[*apiError](err)
		if !ok {
			e = &apiError{500, 4, "Internal error"}
		}
		status = e.status
		out = object{"message": e.message, "returncode": strconv.Itoa(e.code)}
	} else {
		status = http.StatusOK
		if out == nil {
			out = object{"message": "Done", "returncode": "0"}
		}
	}
	if s.Log != nil {
		s.Log(fmt.Sprintf("%s %s %d %s", r.Method, p, status, body))
	}
	if seg := strings.Split(strings.Trim(p, "/"), "/"); err == nil && seg[0] == "reporting" && len(seg) == 3 {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pixel)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Server) route(method string, seg []string, body []byte) (object, error) {
	for i := range seg {
		seg[i], _ = url.PathUnescape(seg[i])
	}
	arg := func(i int) string {
		if i < len(seg) {
			return seg[i]
		}
		return ""
	}
	in := object{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
	}
	switch method + " " + seg[0] {
	case "GET statistics":
		return s.statistics(arg(1), arg(2))
	case "GET utils":
		return s.options(arg(1))
	case "GET reporting":
		if _, g := s.geohost(arg(1)); g == nil {
			return nil, notFound("Geohost")
		}
		return object{"graph": object{"beanGeohostGraph": object{"id": "7", "name": "Queries by country", "geohostid": "1"}, "parameters": nil}}, nil
	case "POST zone":
		name := strings.ToLower(str(in, "name"))
		if s.zones[name] != nil {
			return nil, forbidden("Zone already exists")
		}
		z := &zone{}
		if err := setZone(z, in); err != nil {
			return nil, err
		}
		s.zones[name] = z
		s.nameServers(name, z)
		z.live = slices.Clone(z.records)
		return nil, nil
	case "PUT zone":
		z := s.zones[arg(1)]
		if z == nil {
			return nil, notFound("Zone")
		}
		if err := setZone(z, in); err != nil {
			return nil, err
		}
		s.nameServers(arg(1), z)
		z.live, z.needsCommit = slices.Clone(z.records), false
		return nil, nil
	case "DELETE zone":
		if s.zones[arg(1)] == nil {
			return nil, notFound("Zone")
		}
		delete(s.zones, arg(1))
		return nil, nil
	case "GET zone":
		z := s.zones[arg(1)]
		if z == nil {
			return nil, notFound("Zone")
		}
		return s.showZone(arg(1), z), nil
	case "POST record", "PUT record", "DELETE record":
		z := s.zones[arg(1)]
		if z == nil {
			return nil, notFound("Zone")
		}
		list, ok := in["records"].([]any)
		if !ok {
			return nil, &apiError{500, 4, "Internal error"}
		}
		for _, item := range list {
			m, _ := item.(map[string]any)
			if err := s.record(method, z, m); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case "POST commit":
		if arg(1) == "zone" {
			z := s.zones[arg(2)]
			if z == nil {
				return nil, notFound("Zone")
			}
			z.live, z.needsCommit = slices.Clone(z.records), false
			return nil, nil
		}
		_, g := s.geohost(arg(2))
		if g == nil {
			return nil, notFound("Geohost")
		}
		g.NeedsCommit = s.BrokerDown
		return nil, nil
	case "GET geohost":
		zoneName, g := s.geohost(arg(1))
		if g == nil {
			return nil, notFound("Geohost")
		}
		return object{"geoHost": s.showGeohost(zoneName, g)}, nil
	case "POST geohost":
		z := s.zones[arg(1)]
		if z == nil {
			return nil, notFound("Zone")
		}
		return nil, s.createGeohost(z, in)
	case "PUT geohost":
		_, g := s.geohost(arg(1))
		if g == nil {
			return nil, notFound("Geohost")
		}
		if s.IgnoreGeohostChanges {
			return nil, nil
		}
		return nil, setGeohost(g, in)
	case "DELETE geohost":
		zoneName, g := s.geohost(arg(1))
		if g == nil {
			return nil, notFound("Geohost")
		}
		z := s.zones[zoneName]
		z.geohosts = slices.DeleteFunc(z.geohosts, func(x *Geohost) bool { return x == g })
		return nil, nil
	case "GET target", "POST target", "PUT target", "DELETE target":
		_, g := s.geohost(arg(1))
		if g == nil {
			return nil, notFound("Geohost")
		}
		return s.target(method, g, arg(2), in)
	}
	return nil, &apiError{405, 4, "Method not allowed"}
}

// mapped writes a list the way the API does: null when empty, the bare element
// when there is only one.
func mapped(l []any) any {
	switch len(l) {
	case 0:
		return nil
	case 1:
		return l[0]
	}
	return l
}

func wrap(name string, l []any) any {
	if len(l) == 0 {
		return nil
	}
	return object{name: mapped(l)}
}

func (s *Server) geohost(fqdn string) (string, *Geohost) {
	for name, z := range s.zones {
		for _, g := range z.geohosts {
			if g.Name+"."+name == fqdn {
				return name, g
			}
		}
	}
	return "", nil
}

func (s *Server) showZone(name string, z *zone) object {
	var records, geohosts, forwards []any
	for _, r := range z.records {
		records = append(records, object{
			"id": r.ID, "name": r.Name, "type": r.Type, "value": r.Value,
			"ttl": strconv.Itoa(r.TTL), "readonly": strconv.FormatBool(r.ReadOnly),
		})
	}
	for _, g := range z.geohosts {
		geohosts = append(geohosts, s.showGeohost(name, g))
	}
	for i, f := range z.forwards {
		forwards = append(forwards, object{"id": strconv.Itoa(i + 1), "name": f, "URI": "https://example.net/"})
	}
	return object{
		"zone": object{
			"name": name, "active": strconv.FormatBool(z.active), "needscommit": strconv.FormatBool(z.needsCommit), "postmaster": z.contact,
			"ttl": strconv.Itoa(z.ttl), "serialnumber": "2026122401", "dnssec": "false", "vanitydns": strconv.FormatBool(z.vanity),
		},
		"rrsets":      wrap("rrset", records),
		"geohosts":    wrap("geoHost", geohosts),
		"urlforwards": wrap("urlforward", forwards),
	}
}

func (s *Server) showGeohost(zoneName string, g *Geohost) object {
	var targets, rules []any
	shown := slices.Clone(g.Targets)
	if g.Algorithm == "geolb.weighted" {
		// The real API sorts by weight and reports running totals.
		slices.SortStableFunc(shown, func(a, b Target) int { return a.Weight - b.Weight })
		for i := 1; i < len(shown); i++ {
			shown[i].Weight += shown[i-1].Weight
		}
	}
	for _, t := range shown {
		targets = append(targets, s.showTarget(t))
	}
	for i := range g.GeoRules {
		rules = append(rules, object{
			"sequence": strconv.Itoa(i), "active": "true", "description": "Italy", "primarylb": "geolb.roundrobin", "fallbacklb": "geolb.any",
			"countries": object{"georoutingRuleCountries": object{"countryCode": "IT", "countryName": "Italy"}},
			"targets":   object{"georoutingRuleTargets": object{"address": g.Targets[0].Address, "alias": "", "priority": "primary"}},
		})
	}
	var alerts []any
	for _, id := range g.Alerts {
		alerts = append(alerts, object{"id": id, "name": "Mail"})
	}
	return object{
		"geohostName": g.Name, "zoneName": zoneName, "active": strconv.FormatBool(g.Active), "alerts": wrap("alert", alerts),
		"cdn_cname": g.CDNCname, "cdn_minimumTargets": strconv.Itoa(g.CDNMinimum), "cdn_offload": strconv.FormatBool(g.CDNOffload),
		"cdn_offloadPercentage": strconv.Itoa(g.CDNPercent), "dnsFirewallActive": "false", "metricsExpiryDate": "",
		"howmanyreplies": strconv.Itoa(g.Replies), "lbAlgorithm": g.Algorithm, "TTL": strconv.Itoa(g.TTL),
		"needscommit": strconv.FormatBool(g.NeedsCommit),
		"targets":     wrap("target", targets), "georoutingRules": wrap("georoutingRule", rules),
	}
}

func (s *Server) showTarget(t Target) object {
	var checks []any
	for _, id := range t.Checks {
		n, _ := strconv.Atoi(id)
		checks = append(checks, object{"id": id, "name": s.checks[n-1]})
	}
	return object{
		"address": t.Address, "alias": t.Alias, "active": strconv.FormatBool(t.Active),
		"priority": strconv.Itoa(t.Priority), "weight": strconv.Itoa(t.Weight),
		"schedule": strconv.Itoa(t.Schedule), "reqChecks": strconv.Itoa(t.RequiredChecks),
		"checks": wrap("check", checks),
	}
}

func str(m object, key string) string {
	v, _ := m[key].(string)
	return v
}

func number(m object, key string, low, high int) (int, error) {
	n, err := strconv.Atoi(str(m, key))
	if err != nil || n < low || n > high {
		return 0, bad("Invalid %s, must be between %d and %d", key, low, high)
	}
	return n, nil
}

var (
	legal    = regexp.MustCompile(`^[0-9A-Za-z._-]+$`)
	hostname = regexp.MustCompile(`^([A-Za-z0-9_]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.?$`)
)

func validName(name string, limit int) bool {
	if name == "@" || name == "*" {
		return true
	}
	s := strings.TrimPrefix(name, "*.")
	return len(s) <= limit && legal.MatchString(s) && !strings.Contains(s, "--") && !strings.Contains(s, "..") &&
		!strings.HasPrefix(s, ".") && !strings.HasPrefix(s, "-") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "-")
}

func validValue(rtype, v string) bool {
	fields := strings.Fields(v)
	host := func(h string) bool {
		return h == "@" || len(h) <= 63 && legal.MatchString(h) && (hostname.MatchString(h) || !strings.Contains(h, "--"))
	}
	switch rtype {
	case "A":
		ip, err := netip.ParseAddr(v)
		return err == nil && ip.Is4()
	case "AAAA":
		ip, err := netip.ParseAddr(v)
		return err == nil && ip.Is6()
	case "CNAME", "ALIAS", "NS":
		return host(v)
	case "MX":
		return len(fields) == 2 && host(fields[1]) && !strings.Contains(fields[1], "_")
	case "SRV", "TLSA":
		return len(fields) >= 4
	case "TXT", "CAA", "SPF":
		return v != ""
	}
	return false
}

func (s *Server) record(method string, z *zone, m object) error {
	i := slices.IndexFunc(z.records, func(r Record) bool { return r.ID == str(m, "id") })
	if method == http.MethodDelete {
		if i < 0 || z.records[i].ReadOnly {
			return forbidden("Can't delete record " + str(m, "id"))
		}
		z.records = slices.Delete(z.records, i, i+1)
		z.needsCommit = true
		return nil
	}
	value := str(m, "value")
	if method == http.MethodPost {
		v, err := url.QueryUnescape(value)
		if err != nil {
			return &apiError{500, 4, "Internal error"}
		}
		value = v
	}
	ttl, err := number(m, "ttl", 30, 86400)
	if err != nil {
		return err
	}
	r := Record{Name: str(m, "name"), Type: str(m, "type"), Value: value, TTL: ttl}
	if !validName(r.Name, 63) || !validValue(r.Type, value) {
		return bad("Inconsistent parameters, cannot create record")
	}
	if method == http.MethodPut {
		if i < 0 || z.records[i].ReadOnly {
			return notFound("Record")
		}
		r.ID = z.records[i].ID
		z.records[i] = r
		z.needsCommit = true
		return nil
	}
	if s.MaxRecords > 0 && len(z.records) >= s.MaxRecords {
		return &apiError{403, 5, "Usage limit exceeded"}
	}
	r.ID = s.id()
	z.records = append(z.records, r)
	z.needsCommit = true
	return nil
}

func (s *Server) createGeohost(z *zone, in object) error {
	name := str(in, "name")
	if !validName(name, 128) || name == "@" || strings.HasPrefix(name, "*") {
		return bad("Invalid geohost name")
	}
	taken := slices.Contains(z.forwards, name) ||
		slices.ContainsFunc(z.records, func(r Record) bool { return r.Name == name }) ||
		slices.ContainsFunc(z.geohosts, func(g *Geohost) bool { return g.Name == name })
	if taken {
		return forbidden("Geohost already exists")
	}
	if s.MaxGeohosts > 0 && len(z.geohosts) >= s.MaxGeohosts {
		return &apiError{403, 5, "Usage limit exceeded"}
	}
	g := &Geohost{Name: name}
	if err := setGeohost(g, in); err != nil {
		return err
	}
	z.geohosts = append(z.geohosts, g)
	return nil
}

func setGeohost(g *Geohost, in object) error {
	ttl, err := number(in, "ttl", 15, 86400)
	if err != nil {
		return err
	}
	replies, err := number(in, "howmanyreplies", 1, 16)
	if err != nil {
		return err
	}
	algorithm := str(in, "lbalgorithm")
	if !slices.Contains([]string{"geolb.any", "geolb.georouting", "geolb.priority", "geolb.proximity", "geolb.roundrobin", "geolb.weighted"}, algorithm) {
		return bad("Invalid balancing algorithm")
	}
	if str(in, "cdn_cname") == "" || !validName(str(in, "cdn_cname"), 128) {
		return bad("Invalid CDN CNAME")
	}
	low, err := number(in, "cdn_minimumtargets", 0, 9999)
	if err != nil {
		return err
	}
	percent, err := number(in, "cdn_offloadpercentage", 1, 100)
	if err != nil {
		return err
	}
	list, _ := in["alerts"].([]any)
	g.Alerts = nil
	for _, a := range list {
		m, _ := a.(map[string]any)
		g.Alerts = append(g.Alerts, str(m, "id"))
	}
	g.CDNMinimum, g.CDNPercent = low, percent
	g.TTL, g.Replies, g.Algorithm, g.CDNCname = ttl, replies, algorithm, str(in, "cdn_cname")
	g.Active, g.CDNOffload, g.NeedsCommit = str(in, "active") == "true", str(in, "cdn_offload") == "true", true
	return nil
}

func (s *Server) target(method string, g *Geohost, address string, in object) (object, error) {
	if method == http.MethodPost {
		address = str(in, "address")
	}
	i := slices.IndexFunc(g.Targets, func(t Target) bool { return t.Address == address })
	switch {
	case method == http.MethodPost && i >= 0:
		return nil, forbidden("Target already exists")
	case method != http.MethodPost && i < 0:
		return nil, notFound("Target")
	case method == http.MethodGet:
		return object{"target": s.showTarget(g.Targets[i])}, nil
	case method == http.MethodDelete:
		g.Targets = slices.Delete(g.Targets, i, i+1)
		g.NeedsCommit = true
		return nil, nil
	}
	t := Target{Address: address, Alias: str(in, "alias"), Active: str(in, "active") == "true"}
	if method == http.MethodPut {
		t.Address = str(in, "newname")
	}
	if ip, err := netip.ParseAddr(t.Address); (err == nil && !ip.Is4()) || (err != nil && !validName(t.Address, 128)) {
		return nil, bad("Invalid target address")
	}
	for _, f := range []struct {
		key       string
		low, high int
		to        *int
	}{
		{"priority", 1, 9999, &t.Priority}, {"weight", 1, 99, &t.Weight},
		{"schedule", 5, 86400, &t.Schedule}, {"requiredchecks", 1, 9999, &t.RequiredChecks},
	} {
		n, err := number(in, f.key, f.low, f.high)
		if err != nil {
			return nil, err
		}
		*f.to = n
	}
	checks, _ := in["checks"].([]any)
	for _, c := range checks {
		m, _ := c.(map[string]any)
		n, err := strconv.Atoi(str(m, "id"))
		if err != nil || n < 1 || n > len(s.checks) {
			return nil, notFound("Check")
		}
		t.Checks = append(t.Checks, str(m, "id"))
	}
	if method == http.MethodPut {
		g.Targets[i] = t
	} else {
		g.Targets = append(g.Targets, t)
	}
	g.NeedsCommit = true
	return nil, nil
}

// pixel is a PNG image with one pixel.
var pixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func setZone(z *zone, in object) error {
	ttl, err := number(in, "ttl", 5, 86400)
	if err != nil {
		return err
	}
	if !strings.Contains(str(in, "contactemail"), "@") {
		return bad("'contactemail' invalid")
	}
	z.contact, z.ttl, z.active, z.vanity = str(in, "contactemail"), ttl, str(in, "active") == "true", str(in, "vanitydns") == "true"
	return nil
}

func (s *Server) options(kind string) (object, error) {
	switch kind {
	case "checks":
		var l []any
		for i, name := range s.checks {
			l = append(l, object{
				"id": strconv.Itoa(i + 1), "name": name, "active": "true", "timeout": "5", "typeTag": "check.http",
				"parameters": object{"parameter": []any{
					object{"type": "check.http.port", "value": "80"}, object{"type": "check.http.uri", "value": "/up?key=s3cret"},
					object{"type": "check.http.password", "value": "s3cret"},
				}},
			})
		}
		return object{"check": mapped(l)}, nil
	case "alerts":
		return object{"alert": object{"id": "3", "name": "Mail", "active": "true", "typeTag": "alert.email", "parameters": object{
			"parameter": object{"type": "alert.email.address.to", "value": "s3cret@example.org"}}}}, nil
	case "lbalgorithms":
		var l []any
		for _, tag := range []string{"any", "georouting", "priority", "proximity", "roundrobin", "weighted"} {
			l = append(l, object{"tag": "geolb." + tag, "description": "geolb." + tag})
		}
		return object{"allLBalgorithms": l}, nil
	case "countries":
		return object{"allCountries": []any{object{"code": "IT", "name": "Italy", "regions": nil}, object{"code": "IE", "name": "Ireland", "regions": nil}}}, nil
	}
	return nil, notFound("Method")
}

// statistics makes up numbers that depend only on the position in the list.
func (s *Server) statistics(kind, name string) (object, error) {
	zones, geohosts := []object{}, []object{}
	for zoneName, z := range s.zones {
		var total int
		sets := []object{}
		for i, r := range z.records {
			total += 10 * (i + 1)
			sets = append(sets, object{"recordName": r.Name, "totalRequests": 10 * (i + 1), "recordTypes": []object{{"recordType": r.Type, "totalRequests": 10 * (i + 1)}}})
		}
		zones = append(zones, object{"zoneName": zoneName, "active": z.active, "records": len(z.records), "totalRequests": total, "rrsets": sets})
		for _, g := range z.geohosts {
			o := object{
				"geohostName": g.Name + "." + zoneName, "active": g.Active, "targets": len(g.Targets), "dnsFirewallActive": false,
				// More than fits in 32 bits.
				"totalRequests": 5_000_000_000, "totalResponses": 5_000_000_000,
				"byCountry": []object{{"countryCode": "IE", "name": "Ireland", "totalRequests": 1_000_000_000, "percentageRequests": 20.0}, {"countryCode": "IT", "name": "Italy", "totalRequests": 4_000_000_000, "percentageRequests": 80.0}},
				"byASN":     []object{{"name": "AS3269", "isp": "Telecom Italia", "totalRequests": 4_000_000_000, "percentageRequests": 80.0}},
			}
			geohosts = append(geohosts, o)
			if kind == "geohost" && o["geohostName"] == name {
				return o, nil
			}
		}
		if kind == "zone" && zoneName == name {
			return zones[len(zones)-1], nil
		}
	}
	switch kind {
	case "zones":
		return object{"zones": zones}, nil
	case "geohosts":
		return object{"geohosts": geohosts}, nil
	}
	return nil, notFound("Object")
}
