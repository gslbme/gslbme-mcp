package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/gslbme"
)

const algorithmPrefix = "geolb."

type option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type targetView struct {
	Address        string   `json:"address"`
	Alias          string   `json:"alias,omitempty"`
	Active         bool     `json:"active"`
	Priority       int64    `json:"priority"`
	Weight         int64    `json:"weight"`
	Interval       int64    `json:"check_interval"`
	RequiredChecks int64    `json:"required_checks"`
	Checks         []option `json:"health_checks"`
}

type cdnView struct {
	CNAME          string `json:"cname"`
	MinimumTargets int64  `json:"minimum_targets"`
	Percentage     int64  `json:"percentage"`
}

type ruleView struct {
	Sequence    int64             `json:"sequence"`
	Description string            `json:"description,omitempty"`
	Active      bool              `json:"active"`
	Countries   []string          `json:"countries,omitempty"`
	Algorithm   string            `json:"algorithm"`
	Fallback    string            `json:"fallback_algorithm,omitempty"`
	Targets     map[string]string `json:"targets"`
}

type geohostView struct {
	Geohost     string       `json:"geohost"`
	Zone        string       `json:"zone"`
	Active      bool         `json:"active"`
	Unpublished bool         `json:"unpublished_changes"`
	Algorithm   string       `json:"algorithm"`
	Replies     int64        `json:"replies"`
	TTL         int64        `json:"ttl"`
	Targets     []targetView `json:"targets"`
	Alerts      []option     `json:"alerts"`
	CDNOffload  *cdnView     `json:"cdn_offload,omitempty"`
	Firewall    string       `json:"dns_firewall_policy,omitempty"`
	Rules       []ruleView   `json:"georouting_rules,omitempty"`
	publicationNote
}

type publicationNote struct {
	Published *bool  `json:"published,omitempty"`
	Note      string `json:"note,omitempty"`
}

func options(ids, names []string) []option {
	out := []option{}
	for i, id := range ids {
		o := option{ID: id}
		if i < len(names) {
			o.Name = names[i]
		}
		out = append(out, o)
	}
	return out
}

func viewTarget(t gslbme.Target) targetView {
	return targetView{t.Address, t.Alias, t.Active, t.Priority, t.Weight, t.Schedule, t.RequiredChecks, options(t.CheckIDs, t.CheckNames)}
}

func viewGeohost(g *gslbme.Geohost) geohostView {
	v := geohostView{
		Geohost: g.FQDN(), Zone: g.Zone, Active: g.Active, Unpublished: g.NeedsCommit, Algorithm: strings.TrimPrefix(g.Algorithm, algorithmPrefix),
		Replies: g.Replies, TTL: g.TTL, Targets: []targetView{}, Alerts: options(g.AlertIDs, g.AlertNames),
	}
	for _, t := range g.Targets {
		v.Targets = append(v.Targets, viewTarget(t))
	}
	if g.CDNOffload {
		v.CDNOffload = &cdnView{g.CDNCname, g.CDNMinimum, g.CDNPercent}
	}
	if g.Firewall {
		v.Firewall = g.FirewallName
	}
	for _, r := range g.GeoRules {
		rule := ruleView{
			Sequence: r.Sequence, Description: r.Description, Active: r.Active, Countries: r.Countries, Targets: map[string]string{},
			Algorithm: strings.TrimPrefix(r.Algorithm, algorithmPrefix), Fallback: strings.TrimPrefix(r.Fallback, algorithmPrefix),
		}
		for _, t := range r.Targets {
			rule.Targets[t.Address] = t.Role
		}
		v.Rules = append(v.Rules, rule)
	}
	return v
}

type geohostInput struct {
	Geohost string `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
}

type listGeohostsInput struct {
	Zone string `json:"zone,omitempty" jsonschema:"Only this zone. Default: all zones"`
}

type listOptionsInput struct {
	Kind   string `json:"kind" jsonschema:"What to list"`
	Search string `json:"search,omitempty" jsonschema:"Only entries with this text"`
}

type cdnInput struct {
	CNAME          string `json:"cname" jsonschema:"Hostname of the CDN"`
	MinimumTargets *int64 `json:"minimum_targets,omitempty" jsonschema:"Offload when fewer targets than this are up. Default 1"`
	Percentage     *int64 `json:"percentage,omitempty" jsonschema:"Share of the traffic to offload, 1 to 100. Default 100"`
}

type createGeohostInput struct {
	Zone      string        `json:"zone" jsonschema:"Zone of the geohost, such as example.com"`
	Name      string        `json:"name" jsonschema:"Name inside the zone, such as www. The zone itself and wildcards cannot be geohosts"`
	Algorithm string        `json:"algorithm,omitempty" jsonschema:"How to choose among the targets that are up. Default roundrobin"`
	Replies   *int64        `json:"replies,omitempty" jsonschema:"How many targets to answer with, 1 to 16. Default 1"`
	TTL       *int64        `json:"ttl,omitempty" jsonschema:"15 to 86400 seconds; low values make failover fast. Default 60"`
	Active    *bool         `json:"active,omitempty" jsonschema:"Whether the geohost answers queries. Default true"`
	Targets   []targetInput `json:"targets,omitempty" jsonschema:"Targets to add at once"`
	AlertIDs  []string      `json:"alert_ids,omitempty" jsonschema:"Alerts to send when a target goes up or down, IDs from list_options"`
	CDN       *cdnInput     `json:"cdn_offload,omitempty" jsonschema:"Send traffic to a CDN when too few targets are up"`
	Publish   *bool         `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

type updateGeohostInput struct {
	Geohost    string    `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
	Algorithm  *string   `json:"algorithm,omitempty" jsonschema:"How to choose among the targets that are up"`
	Replies    *int64    `json:"replies,omitempty" jsonschema:"How many targets to answer with, 1 to 16"`
	TTL        *int64    `json:"ttl,omitempty" jsonschema:"15 to 86400 seconds"`
	Active     *bool     `json:"active,omitempty" jsonschema:"false stops all answers for this name"`
	AlertIDs   *[]string `json:"alert_ids,omitempty" jsonschema:"Replaces the list of alerts; an empty list removes all"`
	CDN        *cdnInput `json:"cdn_offload,omitempty" jsonschema:"Switches CDN offload on with these settings"`
	DisableCDN bool      `json:"disable_cdn_offload,omitempty" jsonschema:"true switches CDN offload off"`
	Publish    *bool     `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

type deleteGeohostInput struct {
	Geohost string `json:"geohost" jsonschema:"Full name of the geohost to delete"`
	Confirm string `json:"confirm" jsonschema:"The full name again. Fill it in only after the user has confirmed the deletion of this geohost"`
}

// algorithms of the API, without their prefix.
var algorithms = []any{"roundrobin", "priority", "weighted", "proximity", "georouting", "any"}

const algorithmHelp = " Algorithms: roundrobin takes turns, priority uses the lowest priority number that is up (active/passive), weighted shares by weight, proximity picks the nearest target, georouting follows the rules made in the console, any returns targets in any order."

func (c *cdnInput) apply(g *gslbme.Geohost) {
	g.CDNOffload, g.CDNCname = true, clean(c.CNAME)
	g.CDNMinimum, g.CDNPercent = or(c.MinimumTargets, 1), or(c.Percentage, 100)
}

func checkGeohost(g *gslbme.Geohost) error {
	errs := []error{inRange("ttl", g.TTL, minGeohostTTL, maxTTL), inRange("replies", g.Replies, 1, 16)}
	if g.CDNOffload {
		if g.CDNCname == g.FQDN() {
			errs = append(errs, errors.New("the CDN hostname cannot be the geohost itself"))
		}
		if !strings.Contains(g.CDNCname, ".") {
			errs = append(errs, fmt.Errorf("the CDN hostname %q is not a full name", g.CDNCname))
		}
		errs = append(errs, checkName(g.CDNCname, maxTargetName), inRange("percentage", g.CDNPercent, 1, 100), inRange("minimum_targets", g.CDNMinimum, 1, 9999))
	}
	return errors.Join(errs...)
}

// checkIDs refuses IDs that are not in the list of the account.
func checkIDs(what string, ids, known []string) error {
	for _, id := range ids {
		if !slices.Contains(known, id) {
			return fmt.Errorf("there is no %s with ID %q, get the IDs from list_options", what, id)
		}
	}
	return nil
}

func (s *service) checkAlerts(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	all, err := s.api.ListAlerts(ctx)
	if err != nil {
		return err
	}
	var known []string
	for _, a := range all {
		known = append(known, a.ID)
	}
	return checkIDs("alert", ids, known)
}

func (s *service) addGeohostTools(m *mcp.Server) {
	add(s, m, spec{
		name: "list_geohosts", title: "List geohosts", kind: reads,
		description: "List the geohosts of a zone with algorithm and targets, or of the whole account in short form.",
	}, s.listGeohosts)
	add(s, m, spec{
		name: "get_geohost", title: "Show geohost", kind: reads,
		description: "Show a geohost: algorithm, targets with their health checks, alerts, CDN offload and georouting rules. It does not say which targets are up.",
	}, func(ctx context.Context, in geohostInput) (any, error) {
		g, err := s.geohost(ctx, in.Geohost)
		if err != nil {
			return nil, err
		}
		return viewGeohost(g), nil
	})
	add(s, m, spec{
		name: "list_options", title: "List health checks, alerts and countries", kind: reads,
		description: "List what geohosts and targets can refer to: health_checks and alerts of the account (made in the GSLB.me console), balancing algorithms, or georouting countries.",
		enums:       map[string][]any{"kind": {"health_checks", "alerts", "algorithms", "countries"}},
	}, s.listOptions)
	add(s, m, spec{
		name: "create_geohost", title: "Create geohost", kind: adds,
		description: "Create a geohost, a load balanced hostname, with its targets, and publish it. The name must not have records yet." + algorithmHelp,
		enums:       map[string][]any{"algorithm": algorithms},
	}, s.createGeohost)
	add(s, m, spec{
		name: "update_geohost", title: "Change geohost settings", kind: changes,
		description: "Change settings of a geohost and publish it; fields that are left out stay as they are. Targets have their own tools." + algorithmHelp,
		enums:       map[string][]any{"algorithm": algorithms},
	}, s.updateGeohost)
	add(s, m, spec{
		name: "delete_geohost", title: "Delete geohost", kind: destroys,
		description: "Delete a geohost with its targets, georouting rules, graphs and statistics. Immediate and cannot be undone: the name stops working. The result has the deleted settings.",
	}, func(ctx context.Context, in deleteGeohostInput) (any, error) {
		if clean(in.Confirm) != clean(in.Geohost) {
			return nil, errors.New("confirm must be the full name of the geohost. Ask the user to confirm the deletion first")
		}
		g, err := s.geohost(ctx, in.Geohost)
		if err != nil {
			return nil, err
		}
		if err := s.api.DeleteGeohost(ctx, g.FQDN()); err != nil {
			return nil, changeError(err, "list_geohosts")
		}
		return map[string]any{"deleted_geohost": viewGeohost(g)}, nil
	})
	add(s, m, spec{
		name: "commit_geohost", title: "Publish geohost", kind: publishes,
		description: "Publish all saved changes of a geohost and its targets, whoever made them. Only needed when a result said \"published\": false.",
	}, func(ctx context.Context, in geohostInput) (any, error) {
		g, err := s.geohost(ctx, in.Geohost)
		if err != nil {
			return nil, err
		}
		if err := s.commitGeohost(ctx, g.FQDN()); err != nil {
			return nil, err
		}
		return map[string]any{"geohost": g.FQDN(), "published": true, "had_unpublished_changes": g.NeedsCommit}, nil
	})
}

type geohostSummary struct {
	Geohost     string   `json:"geohost"`
	Active      bool     `json:"active"`
	Unpublished *bool    `json:"unpublished_changes,omitempty"`
	Algorithm   string   `json:"algorithm,omitempty"`
	TargetCount int      `json:"target_count"`
	Targets     []string `json:"targets,omitempty"`
}

func (s *service) listGeohosts(ctx context.Context, in listGeohostsInput) (any, error) {
	out := []geohostSummary{}
	// The list for the whole account does not say in which zone a geohost is.
	// With a limit on zones, read these zones instead.
	names := s.zones
	if in.Zone != "" {
		names = []string{in.Zone}
	}
	if len(names) == 0 {
		all, err := s.api.StatsOfGeohosts(ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range all {
			out = append(out, geohostSummary{Geohost: g.Name, Active: g.Active, TargetCount: g.Targets})
		}
	}
	for _, name := range names {
		z, err := s.zone(ctx, name)
		if err != nil {
			return nil, err
		}
		for _, g := range z.Geohosts {
			v := geohostSummary{Geohost: g.FQDN(), Active: g.Active, Unpublished: &g.NeedsCommit, Algorithm: strings.TrimPrefix(g.Algorithm, algorithmPrefix), TargetCount: len(g.Targets)}
			for _, t := range g.Targets {
				v.Targets = append(v.Targets, t.Address)
			}
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b geohostSummary) int { return strings.Compare(a.Geohost, b.Geohost) })
	return map[string]any{"geohosts": out}, nil
}

// safeParameters are the settings of health checks that hold no secret. All
// others, such as passwords, are never given to the model.
var safeParameters = []string{"port", "uri", "host", "statuscode", "regexp", "folder", "authenabled", "expression", "status", "updated"}

type checkView struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	Active   bool              `json:"active"`
	Timeout  int64             `json:"timeout"`
	Settings map[string]string `json:"settings,omitempty"`
}

func viewCheck(c gslbme.Check) checkView {
	v := checkView{c.ID, c.Name, strings.TrimPrefix(c.Type, "check."), c.Active, c.Timeout, map[string]string{}}
	for _, p := range c.Parameters {
		name := p.Type[strings.LastIndex(p.Type, ".")+1:]
		if !slices.Contains(safeParameters, name) || p.Value == "" {
			continue
		}
		if name == "uri" {
			// The query string can hold an access key.
			if before, _, cut := strings.Cut(p.Value, "?"); cut {
				p.Value = before + "?..."
			}
		}
		v.Settings[name] = p.Value
	}
	return v
}

func (s *service) listOptions(ctx context.Context, in listOptionsInput) (any, error) {
	text := strings.ToLower(strings.TrimSpace(in.Search))
	has := func(v ...string) bool { return strings.Contains(strings.ToLower(strings.Join(v, " ")), text) }
	switch in.Kind {
	case "health_checks":
		all, err := s.api.ListChecks(ctx)
		if err != nil {
			return nil, err
		}
		out := []checkView{}
		for _, c := range all {
			if v := viewCheck(c); has(v.Name, v.Type) {
				out = append(out, v)
			}
		}
		return map[string]any{"health_checks": out}, nil
	case "alerts":
		all, err := s.api.ListAlerts(ctx)
		if err != nil {
			return nil, err
		}
		type view struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Type   string `json:"type"`
			Active bool   `json:"active"`
		}
		out := []view{}
		for _, a := range all {
			if has(a.Name, a.Type) {
				out = append(out, view{a.ID, a.Name, strings.TrimPrefix(a.Type, "alert."), a.Active})
			}
		}
		return map[string]any{"alerts": out}, nil
	case "algorithms":
		all, err := s.api.ListAlgorithms(ctx)
		if err != nil {
			return nil, err
		}
		out := []string{}
		for _, a := range all {
			if has(a.Tag) {
				out = append(out, strings.TrimPrefix(a.Tag, algorithmPrefix))
			}
		}
		return map[string]any{"algorithms": out}, nil
	case "countries":
		all, err := s.api.ListCountries(ctx)
		if err != nil {
			return nil, err
		}
		out := map[string]string{}
		for _, c := range all {
			if has(c.Code, c.Name) {
				out[c.Code] = c.Name
			}
		}
		return map[string]any{"countries": out}, nil
	}
	return nil, fmt.Errorf("unknown kind %q", in.Kind)
}

func (s *service) createGeohost(ctx context.Context, in createGeohostInput) (any, error) {
	z, err := s.zone(ctx, in.Zone)
	if err != nil {
		return nil, err
	}
	if in.Algorithm == "" {
		in.Algorithm = "roundrobin"
	}
	g := &gslbme.Geohost{
		Name: relative(in.Name, z.Name), Zone: z.Name, Active: or(in.Active, true), Algorithm: algorithmPrefix + in.Algorithm,
		Replies: or(in.Replies, 1), TTL: or(in.TTL, 60), AlertIDs: in.AlertIDs, CDNPercent: 100, CDNMinimum: 1,
	}
	if in.CDN != nil {
		in.CDN.apply(g)
	}
	if g.Name == apex || strings.Contains(g.Name, "*") {
		return nil, errors.New("the zone itself and wildcards cannot be geohosts")
	}
	sameName := func(name string) bool { return name == g.Name }
	switch {
	case slices.ContainsFunc(z.Geohosts, func(o gslbme.Geohost) bool { return sameName(o.Name) }):
		return nil, fmt.Errorf("the geohost %s exists already, use update_geohost and the target tools", g.FQDN())
	case slices.ContainsFunc(z.Records, func(r gslbme.Record) bool { return sameName(r.Name) }):
		return nil, fmt.Errorf("%s has records, and a name cannot have both. Delete them first; the name does not answer until the geohost is published", g.FQDN())
	case slices.ContainsFunc(z.URLForwards, sameName):
		return nil, fmt.Errorf("%s is a URL forward, and a name cannot be both", g.FQDN())
	}
	targets := make([]gslbme.Target, 0, len(in.Targets))
	errs := []error{checkName(g.Name, maxGeohostName), checkGeohost(g)}
	var ids []string
	for _, t := range in.Targets {
		v := t.build()
		if slices.ContainsFunc(targets, func(o gslbme.Target) bool { return o.Address == v.Address }) {
			errs = append(errs, fmt.Errorf("the target %s is given twice", v.Address))
		}
		targets, ids = append(targets, v), append(ids, v.CheckIDs...)
		errs = append(errs, validTarget(v))
	}
	if errors.Join(errs...) == nil {
		errs = append(errs, s.checkAlerts(ctx, g.AlertIDs), s.checkChecks(ctx, ids))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("nothing was created:\n%w", err)
	}
	if err := s.api.CreateGeohost(ctx, g); err != nil {
		return nil, changeError(err, "list_geohosts")
	}
	for i, t := range targets {
		if err := s.api.AddTarget(ctx, g.FQDN(), t); err != nil {
			return nil, fmt.Errorf("the geohost %s was created with %d of %d targets and is not published. Adding %s failed: %w. Look with get_geohost, then continue with add_target and commit_geohost",
				g.FQDN(), i, len(targets), t.Address, err)
		}
	}
	return s.finish(ctx, g.FQDN(), false, in.Publish)
}

// finish publishes a changed geohost and returns it as it is now.
func (s *service) finish(ctx context.Context, fqdn string, pendingBefore bool, want *bool) (any, error) {
	p, err := s.publishGeohost(ctx, fqdn, pendingBefore, want)
	if err != nil {
		return nil, err
	}
	g, err := s.api.GetGeohost(ctx, fqdn)
	if err != nil {
		return nil, fmt.Errorf("the change was made (published: %t), but reading the geohost afterwards failed: %w", p.Published, err)
	}
	v := viewGeohost(g)
	v.publicationNote = publicationNote{&p.Published, p.Note}
	if len(g.Targets) == 0 {
		v.Note = strings.TrimSpace(v.Note + " The geohost has no targets yet, so it has nothing to answer with.")
	}
	return v, nil
}

func (s *service) updateGeohost(ctx context.Context, in updateGeohostInput) (any, error) {
	g, err := s.geohost(ctx, in.Geohost)
	if err != nil {
		return nil, err
	}
	old := *g
	if in.Algorithm != nil {
		g.Algorithm = algorithmPrefix + *in.Algorithm
	}
	set(&g.Replies, in.Replies)
	set(&g.TTL, in.TTL)
	set(&g.Active, in.Active)
	set(&g.AlertIDs, in.AlertIDs)
	switch {
	case in.CDN != nil && in.DisableCDN:
		return nil, errors.New("give either cdn_offload or disable_cdn_offload, not both")
	case in.CDN != nil:
		in.CDN.apply(g)
	case in.DisableCDN:
		g.CDNOffload = false
	}
	if settings(&old) == settings(g) {
		return nil, errors.New("nothing to change: the geohost is like this already, or no setting was given")
	}
	if err := checkGeohost(g); err != nil {
		return nil, err
	}
	if in.AlertIDs != nil {
		if err := s.checkAlerts(ctx, g.AlertIDs); err != nil {
			return nil, err
		}
	}
	if err := s.api.ModifyGeohost(ctx, g); err != nil {
		return nil, changeError(err, "get_geohost")
	}
	// Some versions of the API answer "Done" without saving, for example when
	// the account has used up its DNS firewall policies.
	saved, err := s.api.GetGeohost(ctx, g.FQDN())
	if err != nil {
		return nil, changeError(err, "get_geohost")
	}
	if settings(saved) != settings(g) {
		return nil, fmt.Errorf("GSLB.me answered \"Done\" but did not save the change of %s. This is a known fault of older API versions, often when the plan has no DNS firewall policy left. Change it in the GSLB.me console", g.FQDN())
	}
	return s.finish(ctx, g.FQDN(), old.NeedsCommit, in.Publish)
}

// settings returns the settings of a geohost that update_geohost can change,
// for a comparison.
func settings(g *gslbme.Geohost) string {
	alerts := slices.Clone(g.AlertIDs)
	slices.Sort(alerts)
	out := []string{g.Algorithm, strconv.FormatInt(g.Replies, 10), strconv.FormatInt(g.TTL, 10), strconv.FormatBool(g.Active), strings.Join(slices.Compact(alerts), ",")}
	if g.CDNOffload {
		out = append(out, strings.ToLower(g.CDNCname), strconv.FormatInt(g.CDNMinimum, 10), strconv.FormatInt(g.CDNPercent, 10))
	}
	return strings.Join(out, "|")
}
