// Package gslbme is a client for the GSLB.me REST API v3.0: zones, records,
// geohosts, targets, commits, statistics, reporting graphs and dictionaries.
package gslbme

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Record is one resource record of a zone. Name is relative to the zone, "@"
// is the zone apex.
type Record struct {
	ID       string
	Name     string
	Type     string
	Value    string
	TTL      int64
	ReadOnly bool
}

// Target is one endpoint behind a geohost.
type Target struct {
	Address        string
	Alias          string
	Active         bool
	Priority       int64
	Weight         int64
	Schedule       int64
	RequiredChecks int64
	CheckIDs       []string
	CheckNames     []string
}

// GeoRule is a georouting rule of a geohost. The API can only read them.
type GeoRule struct {
	Description string
	Active      bool
	Sequence    int64
	Algorithm   string
	Fallback    string
	Countries   []string
	Targets     []GeoRuleTarget
}

// GeoRuleTarget is a target named in a georouting rule. Role is "primary" or
// "fallback".
type GeoRuleTarget struct {
	Address string
	Role    string
}

// Geohost is a load balanced hostname. Name is relative to the zone.
type Geohost struct {
	Name         string
	Zone         string
	Active       bool
	NeedsCommit  bool
	TTL          int64
	Replies      int64
	Algorithm    string
	Targets      []Target
	AlertIDs     []string
	AlertNames   []string
	CDNOffload   bool
	CDNCname     string
	CDNMinimum   int64
	CDNPercent   int64
	Firewall     bool
	Metrics      bool
	GeoRules     []GeoRule
	FirewallName string
}

// FQDN returns the full name of the geohost, as used in API paths.
func (g *Geohost) FQDN() string { return g.Name + "." + g.Zone }

// Zone is the whole configuration of a zone, including changes that are saved
// but not committed yet.
type Zone struct {
	Name        string
	Active      bool
	NeedsCommit bool
	Contact     string
	TTL         int64
	Serial      int64
	DNSSEC      bool
	VanityDNS   bool
	Records     []Record
	Geohosts    []Geohost
	URLForwards []string
}

// Check is a health check defined in the account.
type Check struct {
	ID         string
	Name       string
	Type       string
	Active     bool
	Timeout    int64
	Parameters []Parameter
}

// Parameter is a setting of a health check. Some hold passwords.
type Parameter struct {
	Type  string
	Value string
}

// Alert is a notification defined in the account. The parameters are left out
// on purpose: they hold passwords and private addresses.
type Alert struct {
	ID     string
	Name   string
	Type   string
	Active bool
}

// Algorithm is a balancing algorithm.
type Algorithm struct {
	Tag         string
	Description string
}

// Country is a country that georouting rules can use.
type Country struct {
	Code string
	Name string
}

// Graph is a reporting graph of a geohost.
type Graph struct {
	ID   string
	Name string
}

// The v3.0 configuration methods answer with the "mapped" JSON notation of
// Jersey 1: numbers and booleans are strings, a list with one element is a
// plain object and an empty list is null. The types below accept both that
// notation and regular JSON.

type text string

func (t *text) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*t = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = text(s)
		return nil
	}
	if b[0] == '{' || b[0] == '[' {
		return fmt.Errorf("expected a scalar, got %.40s", b)
	}
	*t = text(b)
	return nil
}

func (t text) int() int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(string(t)), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func (t text) bool() bool { return strings.EqualFold(string(t), "true") }

type list[T any] []T

func (l *list[T]) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*l = nil
	if len(b) == 0 || bytes.Equal(b, []byte("null")) || bytes.Equal(b, []byte(`""`)) {
		return nil
	}
	if b[0] == '[' {
		var v []T
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*l = v
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*l = list[T]{v}
	return nil
}

type rawRecord struct {
	ID       text `json:"id"`
	Name     text `json:"name"`
	Type     text `json:"type"`
	Value    text `json:"value"`
	TTL      text `json:"ttl"`
	ReadOnly text `json:"readonly"`
}

type rawCheck struct {
	ID         text `json:"id"`
	Name       text `json:"name"`
	Type       text `json:"typeTag"`
	Active     text `json:"active"`
	Timeout    text `json:"timeout"`
	Parameters *struct {
		Parameter list[struct {
			Type  text `json:"type"`
			Value text `json:"value"`
		}] `json:"parameter"`
	} `json:"parameters"`
}

type rawChecks struct {
	Check list[rawCheck] `json:"check"`
}

type rawTarget struct {
	Address   text       `json:"address"`
	Alias     text       `json:"alias"`
	Active    text       `json:"active"`
	Priority  text       `json:"priority"`
	Weight    text       `json:"weight"`
	Schedule  text       `json:"schedule"`
	ReqChecks text       `json:"reqChecks"`
	Checks    *rawChecks `json:"checks"`
}

type rawGeohost struct {
	Name           text `json:"geohostName"`
	Zone           text `json:"zoneName"`
	Active         text `json:"active"`
	NeedsCommit    text `json:"needscommit"`
	TTL            text `json:"TTL"`
	Replies        text `json:"howmanyreplies"`
	Algorithm      text `json:"lbAlgorithm"`
	CDNOffload     text `json:"cdn_offload"`
	CDNCname       text `json:"cdn_cname"`
	CDNMinimum     text `json:"cdn_minimumTargets"`
	CDNPercent     text `json:"cdn_offloadPercentage"`
	Firewall       text `json:"dnsFirewallActive"`
	FirewallPolicy text `json:"dnsFirewallPolicy"`
	MetricsExpiry  text `json:"metricsExpiryDate"`
	Alerts         *struct {
		Alert list[rawCheck] `json:"alert"`
	} `json:"alerts"`
	Targets *struct {
		Target list[rawTarget] `json:"target"`
	} `json:"targets"`
	Rules *struct {
		Rule list[rawRule] `json:"georoutingRule"`
	} `json:"georoutingRules"`
}

type rawRule struct {
	Description text `json:"description"`
	Active      text `json:"active"`
	Sequence    text `json:"sequence"`
	Primary     text `json:"primarylb"`
	Fallback    text `json:"fallbacklb"`
	Countries   *struct {
		Country list[struct {
			Name text `json:"countryName"`
			Code text `json:"countryCode"`
		}] `json:"georoutingRuleCountries"`
	} `json:"countries"`
	Targets *struct {
		Target list[struct {
			Address  text `json:"address"`
			Priority text `json:"priority"`
		}] `json:"georoutingRuleTargets"`
	} `json:"targets"`
}

type rawGeohosts struct {
	GeoHost list[rawGeohost] `json:"geoHost"`
}

type rawZone struct {
	Zone *struct {
		Name        text `json:"name"`
		Active      text `json:"active"`
		NeedsCommit text `json:"needscommit"`
		Contact     text `json:"postmaster"`
		TTL         text `json:"ttl"`
		Serial      text `json:"serialnumber"`
		DNSSEC      text `json:"dnssec"`
		VanityDNS   text `json:"vanitydns"`
	} `json:"zone"`
	RRSets *struct {
		RRSet list[rawRecord] `json:"rrset"`
	} `json:"rrsets"`
	Geohosts    *rawGeohosts `json:"geohosts"`
	URLForwards *struct {
		URLForward list[struct {
			Name text `json:"name"`
		}] `json:"urlforward"`
	} `json:"urlforwards"`
}

func (r *rawZone) convert() (*Zone, error) {
	if r.Zone == nil || r.Zone.Name == "" {
		return nil, fmt.Errorf("unexpected answer: no zone in the response")
	}
	z := &Zone{
		Name:        strings.ToLower(string(r.Zone.Name)),
		Active:      r.Zone.Active.bool(),
		NeedsCommit: r.Zone.NeedsCommit.bool(),
		Contact:     string(r.Zone.Contact),
		TTL:         r.Zone.TTL.int(),
		Serial:      r.Zone.Serial.int(),
		DNSSEC:      r.Zone.DNSSEC.bool(),
		VanityDNS:   r.Zone.VanityDNS.bool(),
	}
	if r.RRSets != nil {
		for _, rr := range r.RRSets.RRSet {
			z.Records = append(z.Records, Record{
				ID:       string(rr.ID),
				Name:     strings.ToLower(string(rr.Name)),
				Type:     strings.ToUpper(string(rr.Type)),
				Value:    string(rr.Value),
				TTL:      rr.TTL.int(),
				ReadOnly: rr.ReadOnly.bool(),
			})
		}
	}
	if r.Geohosts != nil {
		z.Geohosts = r.Geohosts.convert()
	}
	if r.URLForwards != nil {
		for _, u := range r.URLForwards.URLForward {
			z.URLForwards = append(z.URLForwards, strings.ToLower(string(u.Name)))
		}
	}
	return z, nil
}

func (r *rawGeohosts) convert() []Geohost {
	var out []Geohost
	for _, g := range r.GeoHost {
		v := Geohost{
			Name:         strings.ToLower(string(g.Name)),
			Zone:         strings.ToLower(string(g.Zone)),
			Active:       g.Active.bool(),
			NeedsCommit:  g.NeedsCommit.bool(),
			TTL:          g.TTL.int(),
			Replies:      g.Replies.int(),
			Algorithm:    string(g.Algorithm),
			CDNOffload:   g.CDNOffload.bool(),
			CDNCname:     string(g.CDNCname),
			CDNMinimum:   g.CDNMinimum.int(),
			CDNPercent:   g.CDNPercent.int(),
			Firewall:     g.Firewall.bool(),
			FirewallName: string(g.FirewallPolicy),
			Metrics:      g.MetricsExpiry != "",
		}
		if g.Alerts != nil {
			for _, a := range g.Alerts.Alert {
				v.AlertIDs = append(v.AlertIDs, string(a.ID))
				v.AlertNames = append(v.AlertNames, string(a.Name))
			}
		}
		if g.Rules != nil {
			for _, rule := range g.Rules.Rule {
				v.GeoRules = append(v.GeoRules, rule.convert())
			}
		}
		if g.Targets != nil {
			for _, t := range g.Targets.Target {
				v.Targets = append(v.Targets, t.convert())
			}
		}
		out = append(out, v)
	}
	return out
}

func (t *rawTarget) convert() Target {
	out := Target{
		Address:        strings.ToLower(string(t.Address)),
		Alias:          string(t.Alias),
		Active:         t.Active.bool(),
		Priority:       t.Priority.int(),
		Weight:         t.Weight.int(),
		Schedule:       t.Schedule.int(),
		RequiredChecks: t.ReqChecks.int(),
	}
	if t.Checks != nil {
		for _, c := range t.Checks.Check {
			out.CheckIDs = append(out.CheckIDs, string(c.ID))
			out.CheckNames = append(out.CheckNames, string(c.Name))
		}
	}
	return out
}

func (r *rawRule) convert() GeoRule {
	out := GeoRule{
		Description: string(r.Description),
		Active:      r.Active.bool(),
		Sequence:    r.Sequence.int(),
		Algorithm:   string(r.Primary),
		Fallback:    string(r.Fallback),
	}
	if r.Countries != nil {
		for _, c := range r.Countries.Country {
			if c.Code != "" {
				out.Countries = append(out.Countries, string(c.Code))
			} else {
				out.Countries = append(out.Countries, string(c.Name))
			}
		}
	}
	if r.Targets != nil {
		for _, t := range r.Targets.Target {
			out.Targets = append(out.Targets, GeoRuleTarget{Address: strings.ToLower(string(t.Address)), Role: string(t.Priority)})
		}
	}
	return out
}
