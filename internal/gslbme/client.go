package gslbme

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

// DefaultBaseURL is the public GSLB.me API endpoint.
const DefaultBaseURL = "https://api.gslb.me/3.0"

// Return codes the API puts in the body next to the HTTP status.
const (
	CodeOK             = 0
	CodeNotFound       = 2
	CodeBadParameter   = 3
	CodeInternal       = 4
	CodeUsageExceeded  = 5
	CodeForbidden      = 6
	maxResponseBytes   = 64 << 20
	placeholderCDN     = "unused.example.com"
	readAttempts       = 3
	maxErrorBodyLength = 300
)

// APIError is an answer of the API that is not a success.
type APIError struct {
	Method  string
	Path    string
	Status  int
	Code    int
	Message string
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("GSLB.me API: %s %s: HTTP %d", e.Method, e.Path, e.Status)
	switch {
	case e.Status == http.StatusUnauthorized:
		return s + ": authentication failed, check the username (e-mail address) and the API password"
	case e.Code == CodeUsageExceeded:
		return s + ": account limit reached: " + e.Message
	case e.Message != "":
		return s + ": " + e.Message
	}
	return s
}

// IsRejected reports whether the API understood the request and refused it, as
// opposed to failing. Sending the same request again gives the same answer.
func IsRejected(err error) bool {
	e, ok := errors.AsType[*APIError](err)
	return ok && e.Status >= 400 && e.Status < 500 && e.Status != http.StatusRequestTimeout &&
		e.Status != http.StatusUnauthorized && e.Status != http.StatusTooManyRequests
}

// IsUnauthorized reports whether the credentials were refused.
func IsUnauthorized(err error) bool {
	e, ok := errors.AsType[*APIError](err)
	return ok && e.Status == http.StatusUnauthorized
}

// IsNotFound reports whether the zone, geohost, target or graph does not exist
// in this account.
func IsNotFound(err error) bool {
	e, ok := errors.AsType[*APIError](err)
	return ok && e.Status == http.StatusNotFound
}

// Observer is told about every HTTP request. operation is a fixed name such as
// "get_zone"; status is 0 if there was no HTTP answer.
type Observer func(operation string, status int, elapsed time.Duration)

// Options configures a Client.
type Options struct {
	BaseURL   string
	Username  string
	Password  string
	UserAgent string
	// Timeout of a single HTTP request.
	Timeout time.Duration
	// RequestsPerSecond limits the request rate; 0 means no limit.
	RequestsPerSecond float64
	HTTPClient        *http.Client
	Observer          Observer
}

// Client talks to the REST API. It is safe for concurrent use.
type Client struct {
	base      string
	username  string
	password  string
	userAgent string
	http      *http.Client
	limiter   *rate.Limiter
	observe   Observer
	retryWait time.Duration
}

// New checks the options and returns a Client. It does not contact the API.
func New(o Options) (*Client, error) {
	if o.BaseURL == "" {
		o.BaseURL = DefaultBaseURL
	}
	u, err := url.Parse(o.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid API URL: %w", err)
	}
	if u.Scheme == "http" && !isLoopback(u.Hostname()) {
		return nil, errors.New("invalid API URL: https is required, the password would be sent in clear text")
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return nil, fmt.Errorf("invalid API URL %q: expected something like %s", u.Redacted(), DefaultBaseURL)
	}
	if o.Username == "" || o.Password == "" {
		return nil, errors.New("the GSLB.me username and API password are required")
	}
	if strings.Contains(o.Username, ":") {
		return nil, errors.New("the GSLB.me username cannot contain ':'")
	}
	hc := o.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: o.Timeout}
	}
	// A redirect would turn a POST into a GET and could leak the credentials.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	limit := rate.Inf
	if o.RequestsPerSecond > 0 {
		limit = rate.Limit(o.RequestsPerSecond)
	}
	obs := o.Observer
	if obs == nil {
		obs = func(string, int, time.Duration) {}
	}
	return &Client{
		base:      strings.TrimRight(o.BaseURL, "/"),
		username:  o.Username,
		password:  o.Password,
		userAgent: o.UserAgent,
		http:      hc,
		limiter:   rate.NewLimiter(limit, max(1, int(o.RequestsPerSecond))),
		observe:   obs,
		retryWait: 500 * time.Millisecond,
	}, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

func path(segments ...string) string {
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(s))
	}
	return b.String()
}

// get retries on network errors, 429 and 5xx: reads have no side effects.
func (c *Client) get(ctx context.Context, op, p string, out any) error {
	body, err := c.read(ctx, op, p)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GSLB.me API: GET %s: cannot read the answer (is the API URL right?): %w", p, err)
	}
	return nil
}

func (c *Client) read(ctx context.Context, op, p string) ([]byte, error) {
	var err error
	for attempt := range readAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.retryWait << (attempt - 1)):
			}
		}
		var body []byte
		body, err = c.once(ctx, op, http.MethodGet, p, nil)
		if err == nil {
			return body, nil
		}
		if IsRejected(err) || IsUnauthorized(err) || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, err
}

// write sends a change once. It is not retried here: after a timeout nobody
// knows if the change was saved, and the caller has to look.
func (c *Client) write(ctx context.Context, op, method, p string, in any) error {
	body, err := c.once(ctx, op, method, p, in)
	if err != nil {
		return err
	}
	var r struct {
		Code    *text `json:"returncode"`
		Message text  `json:"message"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.Code == nil {
		return fmt.Errorf("GSLB.me API: %s %s: unexpected answer %q (is the API URL right?)", method, p, shorten(body))
	}
	if code := r.Code.int(); code != CodeOK {
		return &APIError{Method: method, Path: p, Status: http.StatusOK, Code: int(code), Message: string(r.Message)}
	}
	return nil
}

func (c *Client) once(ctx context.Context, op, method, p string, in any) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+p, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.username, c.password)
	req.Header.Set("Accept", accept(op))
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		c.observe(op, 0, time.Since(start))
		return nil, fmt.Errorf("GSLB.me API: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	c.observe(op, resp.StatusCode, time.Since(start))
	if err != nil {
		return nil, fmt.Errorf("GSLB.me API: %s %s: %w", method, p, err)
	}
	if len(b) > maxResponseBytes {
		return nil, fmt.Errorf("GSLB.me API: %s %s: the answer is too large", method, p)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &APIError{Method: method, Path: p, Status: resp.StatusCode, Code: -1}
		var r struct {
			Code    text `json:"returncode"`
			Message text `json:"message"`
		}
		if json.Unmarshal(b, &r) == nil && r.Code != "" {
			e.Code, e.Message = int(r.Code.int()), string(r.Message)
		} else if !bytes.HasPrefix(bytes.TrimSpace(b), []byte("<")) {
			e.Message = shorten(b)
		}
		return nil, e
	}
	return b, nil
}

func shorten(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > maxErrorBodyLength {
		s = s[:maxErrorBodyLength] + "..."
	}
	return s
}

// CreateZone creates a zone, with immediate effect.
func (c *Client) CreateZone(ctx context.Context, z *Zone) error {
	b := zoneToBody(z)
	b.Name = z.Name
	return c.write(ctx, "create_zone", http.MethodPost, "/zone", b)
}

// ModifyZone saves the settings of a zone and publishes the zone, including
// record changes that were not committed yet.
func (c *Client) ModifyZone(ctx context.Context, z *Zone) error {
	return c.write(ctx, "modify_zone", http.MethodPut, path("zone", z.Name), zoneToBody(z))
}

// DeleteZone deletes a zone with its records and geohosts, with immediate
// effect.
func (c *Client) DeleteZone(ctx context.Context, zone string) error {
	return c.write(ctx, "delete_zone", http.MethodDelete, path("zone", zone), nil)
}

type zoneBody struct {
	Name      string `json:"name,omitempty"`
	Contact   string `json:"contactemail"`
	Active    string `json:"active"`
	TTL       string `json:"ttl"`
	VanityDNS string `json:"vanitydns"`
}

func zoneToBody(z *Zone) zoneBody {
	return zoneBody{
		Contact: z.Contact, Active: strconv.FormatBool(z.Active), TTL: strconv.FormatInt(z.TTL, 10),
		// Without this field the API switches vanity name servers off.
		VanityDNS: strconv.FormatBool(z.VanityDNS),
	}
}

// GetZone returns the whole configuration of a zone.
func (c *Client) GetZone(ctx context.Context, zone string) (*Zone, error) {
	var r rawZone
	if err := c.get(ctx, "get_zone", path("zone", zone), &r); err != nil {
		return nil, err
	}
	z, err := r.convert()
	if err != nil {
		return nil, fmt.Errorf("GSLB.me API: zone %s: %w", zone, err)
	}
	for i := range z.Geohosts {
		if err := c.fixWeights(ctx, &z.Geohosts[i]); err != nil {
			return nil, err
		}
	}
	return z, nil
}

// weighted is the algorithm whose targets are reported in a special way.
const weighted = "geolb.weighted"

// fixWeights recovers the weights of the targets of a weighted geohost. There,
// the API reports running totals: weights 10 and 20 arrive as 10 and 30. The
// method for a single target reports the real weight, so the last target tells
// whether the list holds totals.
func (c *Client) fixWeights(ctx context.Context, g *Geohost) error {
	n := len(g.Targets)
	if g.Algorithm != weighted || n < 2 {
		return nil
	}
	last := g.Targets[n-1]
	var r struct {
		Target list[rawTarget] `json:"target"`
	}
	if err := c.get(ctx, "get_target", path("target", g.FQDN(), last.Address), &r); err != nil {
		return err
	}
	if len(r.Target) != 1 {
		return fmt.Errorf("GSLB.me API: target %s of geohost %s: unexpected answer", last.Address, g.FQDN())
	}
	if r.Target[0].convert().Weight == last.Weight {
		return nil
	}
	for i := n - 1; i > 0; i-- {
		g.Targets[i].Weight -= g.Targets[i-1].Weight
	}
	return nil
}

// ListChecks returns the health checks available to the account.
func (c *Client) ListChecks(ctx context.Context) ([]Check, error) {
	var r rawChecks
	if err := c.get(ctx, "list_checks", "/utils/checks", &r); err != nil {
		return nil, err
	}
	out := make([]Check, 0, len(r.Check))
	for _, k := range r.Check {
		v := Check{ID: string(k.ID), Name: string(k.Name), Type: string(k.Type), Active: k.Active.bool(), Timeout: k.Timeout.int()}
		if k.Parameters != nil {
			for _, p := range k.Parameters.Parameter {
				v.Parameters = append(v.Parameters, Parameter{Type: string(p.Type), Value: string(p.Value)})
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// ListAlerts returns the alerts available to the account.
func (c *Client) ListAlerts(ctx context.Context) ([]Alert, error) {
	var r struct {
		Alert list[rawCheck] `json:"alert"`
	}
	if err := c.get(ctx, "list_alerts", "/utils/alerts", &r); err != nil {
		return nil, err
	}
	out := make([]Alert, 0, len(r.Alert))
	for _, a := range r.Alert {
		out = append(out, Alert{ID: string(a.ID), Name: string(a.Name), Type: string(a.Type), Active: a.Active.bool()})
	}
	return out, nil
}

// ListAlgorithms returns the balancing algorithms.
func (c *Client) ListAlgorithms(ctx context.Context) ([]Algorithm, error) {
	var r struct {
		All list[struct {
			Tag         text `json:"tag"`
			Description text `json:"description"`
		}] `json:"allLBalgorithms"`
	}
	if err := c.get(ctx, "list_algorithms", "/utils/lbalgorithms", &r); err != nil {
		return nil, err
	}
	out := make([]Algorithm, 0, len(r.All))
	for _, a := range r.All {
		out = append(out, Algorithm{Tag: string(a.Tag), Description: string(a.Description)})
	}
	return out, nil
}

// ListCountries returns the countries known to georouting.
func (c *Client) ListCountries(ctx context.Context) ([]Country, error) {
	var r struct {
		All list[struct {
			Code text `json:"code"`
			Name text `json:"name"`
		}] `json:"allCountries"`
	}
	if err := c.get(ctx, "list_countries", "/utils/countries", &r); err != nil {
		return nil, err
	}
	out := make([]Country, 0, len(r.All))
	for _, a := range r.All {
		out = append(out, Country{Code: string(a.Code), Name: string(a.Name)})
	}
	return out, nil
}

type recordBody struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Type  string `json:"type,omitempty"`
	Value string `json:"value,omitempty"`
	TTL   string `json:"ttl,omitempty"`
}

type recordsBody struct {
	Records []recordBody `json:"records"`
}

// AddRecords adds records. They go live with CommitZone. If the API refuses a
// record, the ones before it are already saved.
func (c *Client) AddRecords(ctx context.Context, zone string, records []Record) error {
	var b recordsBody
	for _, r := range records {
		b.Records = append(b.Records, recordBody{
			Name: r.Name, Type: r.Type, TTL: strconv.FormatInt(r.TTL, 10),
			// The API URL-decodes the value on POST, and only on POST.
			Value: url.QueryEscape(r.Value),
		})
	}
	return c.write(ctx, "add_records", http.MethodPost, path("record", zone), b)
}

// ModifyRecords overwrites existing records, found by ID.
func (c *Client) ModifyRecords(ctx context.Context, zone string, records []Record) error {
	var b recordsBody
	for _, r := range records {
		b.Records = append(b.Records, recordBody{
			ID: r.ID, Name: r.Name, Type: r.Type, Value: r.Value, TTL: strconv.FormatInt(r.TTL, 10),
		})
	}
	return c.write(ctx, "modify_records", http.MethodPut, path("record", zone), b)
}

// DeleteRecords deletes records by ID.
func (c *Client) DeleteRecords(ctx context.Context, zone string, records []Record) error {
	var b recordsBody
	for _, r := range records {
		b.Records = append(b.Records, recordBody{ID: r.ID})
	}
	return c.write(ctx, "delete_records", http.MethodDelete, path("record", zone), b)
}

// CommitZone publishes the saved records of a zone.
func (c *Client) CommitZone(ctx context.Context, zone string) error {
	return c.write(ctx, "commit_zone", http.MethodPost, path("commit", "zone", zone), nil)
}

// GetGeohost returns a geohost, or an APIError with status 404.
func (c *Client) GetGeohost(ctx context.Context, fqdn string) (*Geohost, error) {
	var r rawGeohosts
	if err := c.get(ctx, "get_geohost", path("geohost", fqdn), &r); err != nil {
		return nil, err
	}
	g := r.convert()
	if len(g) != 1 {
		return nil, fmt.Errorf("GSLB.me API: geohost %s: unexpected answer", fqdn)
	}
	if err := c.fixWeights(ctx, &g[0]); err != nil {
		return nil, err
	}
	return &g[0], nil
}

type idBody struct {
	ID string `json:"id"`
}

func ids(in []string) []idBody {
	out := make([]idBody, 0, len(in))
	for _, id := range in {
		out = append(out, idBody{id})
	}
	return out
}

type geohostBody struct {
	Name       string   `json:"name,omitempty"`
	Active     string   `json:"active"`
	Alerts     []idBody `json:"alerts"`
	CDNCname   string   `json:"cdn_cname"`
	CDNMinimum string   `json:"cdn_minimumtargets"`
	CDNOffload string   `json:"cdn_offload"`
	CDNPercent string   `json:"cdn_offloadpercentage"`
	Replies    string   `json:"howmanyreplies"`
	Algorithm  string   `json:"lbalgorithm"`
	TTL        string   `json:"ttl"`
}

func geohostToBody(g *Geohost) geohostBody {
	b := geohostBody{
		Active:     strconv.FormatBool(g.Active),
		Alerts:     ids(g.AlertIDs),
		CDNCname:   g.CDNCname,
		CDNMinimum: strconv.FormatInt(max(1, g.CDNMinimum), 10),
		CDNOffload: strconv.FormatBool(g.CDNOffload),
		CDNPercent: strconv.FormatInt(g.CDNPercent, 10),
		Replies:    strconv.FormatInt(g.Replies, 10),
		Algorithm:  g.Algorithm,
		TTL:        strconv.FormatInt(g.TTL, 10),
	}
	// Every field is required, and the CNAME must be a valid name even when
	// CDN offload is off.
	if b.CDNCname == "" {
		b.CDNCname = placeholderCDN
	}
	if g.CDNPercent < 1 || g.CDNPercent > 100 {
		b.CDNPercent = "100"
	}
	return b
}

// CreateGeohost adds a geohost without targets.
func (c *Client) CreateGeohost(ctx context.Context, g *Geohost) error {
	b := geohostToBody(g)
	b.Name = g.Name
	return c.write(ctx, "create_geohost", http.MethodPost, path("geohost", g.Zone), b)
}

// ModifyGeohost saves the settings of an existing geohost, not its targets.
func (c *Client) ModifyGeohost(ctx context.Context, g *Geohost) error {
	return c.write(ctx, "modify_geohost", http.MethodPut, path("geohost", g.FQDN()), geohostToBody(g))
}

// DeleteGeohost deletes a geohost and its targets, with immediate effect.
func (c *Client) DeleteGeohost(ctx context.Context, fqdn string) error {
	return c.write(ctx, "delete_geohost", http.MethodDelete, path("geohost", fqdn), nil)
}

// CommitGeohost publishes a geohost and its targets.
func (c *Client) CommitGeohost(ctx context.Context, fqdn string) error {
	return c.write(ctx, "commit_geohost", http.MethodPost, path("commit", "geohost", fqdn), nil)
}

type targetBody struct {
	Address   string   `json:"address,omitempty"`
	NewName   string   `json:"newname,omitempty"`
	Alias     string   `json:"alias"`
	Active    string   `json:"active"`
	Priority  string   `json:"priority"`
	Weight    string   `json:"weight"`
	Schedule  string   `json:"schedule"`
	ReqChecks string   `json:"requiredchecks"`
	Checks    []idBody `json:"checks"`
}

func targetToBody(t Target) targetBody {
	return targetBody{
		Alias:     t.Alias,
		Active:    strconv.FormatBool(t.Active),
		Priority:  strconv.FormatInt(t.Priority, 10),
		Weight:    strconv.FormatInt(t.Weight, 10),
		Schedule:  strconv.FormatInt(t.Schedule, 10),
		ReqChecks: strconv.FormatInt(t.RequiredChecks, 10),
		Checks:    ids(t.CheckIDs),
	}
}

// AddTarget adds a target to a geohost.
func (c *Client) AddTarget(ctx context.Context, geohost string, t Target) error {
	b := targetToBody(t)
	b.Address = t.Address
	return c.write(ctx, "add_target", http.MethodPost, path("target", geohost), b)
}

// ModifyTarget changes the target that now has the given address. The address
// itself can change too, and the target keeps its place in georouting rules.
func (c *Client) ModifyTarget(ctx context.Context, geohost, address string, t Target) error {
	b := targetToBody(t)
	b.NewName = t.Address
	return c.write(ctx, "modify_target", http.MethodPut, path("target", geohost, address), b)
}

// DeleteTarget removes a target from a geohost.
func (c *Client) DeleteTarget(ctx context.Context, geohost, address string) error {
	return c.write(ctx, "delete_target", http.MethodDelete, path("target", geohost, address), nil)
}

// accept returns the Accept header. The method for graphs only makes images.
func accept(op string) string {
	if op == "get_graph" {
		return "image/png, application/json;q=0.5"
	}
	return "application/json"
}
