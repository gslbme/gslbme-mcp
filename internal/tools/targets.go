package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/gslbme"
)

type targetInput struct {
	Address        string   `json:"address" jsonschema:"IPv4 address or hostname"`
	Alias          string   `json:"alias,omitempty" jsonschema:"Label for people, letters, digits, dots and dashes"`
	Active         *bool    `json:"active,omitempty" jsonschema:"false takes the target out of service. Default true"`
	Priority       *int64   `json:"priority,omitempty" jsonschema:"1 to 9999, lowest first, for the algorithm priority. Default 1"`
	Weight         *int64   `json:"weight,omitempty" jsonschema:"1 to 99, share of the answers, for the algorithm weighted. Default 1"`
	Interval       *int64   `json:"check_interval,omitempty" jsonschema:"Seconds between health checks, 5 to 86400. Default 30"`
	RequiredChecks *int64   `json:"required_checks,omitempty" jsonschema:"How many health checks must pass for the target to be up. Default: all of them"`
	HealthCheckIDs []string `json:"health_check_ids" jsonschema:"IDs from list_options. Needed for failover"`
}

func (t *targetInput) build() gslbme.Target {
	return gslbme.Target{
		Address: clean(t.Address), Alias: strings.TrimSpace(t.Alias), Active: or(t.Active, true), Priority: or(t.Priority, 1),
		Weight: or(t.Weight, 1), Schedule: or(t.Interval, 30), CheckIDs: t.HealthCheckIDs,
		RequiredChecks: or(t.RequiredChecks, max(1, int64(len(t.HealthCheckIDs)))),
	}
}

func validTarget(t gslbme.Target) error {
	errs := []error{
		checkTarget(t.Address), inRange("priority", t.Priority, 1, 9999), inRange("weight", t.Weight, 1, 99),
		inRange("check_interval", t.Schedule, 5, maxTTL), inRange("required_checks", t.RequiredChecks, 1, 9999),
	}
	if t.Alias != "" {
		if err := checkTarget(t.Alias); err != nil {
			errs = append(errs, fmt.Errorf("alias: %w", err))
		}
	}
	if n := len(t.CheckIDs); n > 0 && t.RequiredChecks > int64(n) {
		errs = append(errs, fmt.Errorf("required_checks is %d but the target has %d health checks, so it would never be up", t.RequiredChecks, n))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("target %s: %w", t.Address, err)
	}
	return nil
}

func (s *service) checkChecks(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	all, err := s.api.ListChecks(ctx)
	if err != nil {
		return err
	}
	var known []string
	for _, c := range all {
		known = append(known, c.ID)
	}
	return checkIDs("health check", ids, known)
}

type addTargetInput struct {
	Geohost string `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
	targetInput
	Publish *bool `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

type updateTargetInput struct {
	Geohost        string    `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
	Address        string    `json:"address" jsonschema:"Present address of the target"`
	NewAddress     *string   `json:"new_address,omitempty" jsonschema:"New IPv4 address or hostname; the target keeps its place in georouting rules"`
	Alias          *string   `json:"alias,omitempty" jsonschema:"New label; empty removes it"`
	Active         *bool     `json:"active,omitempty" jsonschema:"false takes the target out of service, for example for maintenance; true puts it back"`
	Priority       *int64    `json:"priority,omitempty" jsonschema:"1 to 9999, lowest first"`
	Weight         *int64    `json:"weight,omitempty" jsonschema:"1 to 99"`
	Interval       *int64    `json:"check_interval,omitempty" jsonschema:"Seconds between health checks, 5 to 86400"`
	RequiredChecks *int64    `json:"required_checks,omitempty" jsonschema:"How many health checks must pass"`
	HealthCheckIDs *[]string `json:"health_check_ids,omitempty" jsonschema:"Replaces the list of health checks, IDs from list_options"`
	Publish        *bool     `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

type deleteTargetInput struct {
	Geohost string `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
	Address string `json:"address" jsonschema:"Address of the target to delete"`
	Publish *bool  `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

func (s *service) addTargetTools(m *mcp.Server) {
	add(s, m, spec{
		name: "add_target", title: "Add target", kind: adds,
		description: "Add a target to a geohost and publish it. On some plans a third target turns a free geohost into a paid one: tell the user before adding it.",
	}, func(ctx context.Context, in addTargetInput) (any, error) {
		g, err := s.geohost(ctx, in.Geohost)
		if err != nil {
			return nil, err
		}
		t := in.build()
		if findTarget(g, t.Address) >= 0 {
			return nil, fmt.Errorf("%s has the target %s already, use update_target", g.FQDN(), t.Address)
		}
		if err := validTarget(t); err != nil {
			return nil, err
		}
		if err := s.checkChecks(ctx, t.CheckIDs); err != nil {
			return nil, err
		}
		if err := s.api.AddTarget(ctx, g.FQDN(), t); err != nil {
			return nil, changeError(err, "get_geohost")
		}
		return s.finish(ctx, g.FQDN(), g.NeedsCommit, in.Publish)
	})

	add(s, m, spec{
		name: "update_target", title: "Change target", kind: changes,
		description: "Change a target of a geohost and publish it; fields that are left out stay as they are. To take a server out for maintenance set active to false instead of deleting it.",
	}, func(ctx context.Context, in updateTargetInput) (any, error) {
		g, at, err := s.target(ctx, in.Geohost, in.Address)
		if err != nil {
			return nil, err
		}
		old := g.Targets[at]
		t := old
		if in.NewAddress != nil {
			t.Address = clean(*in.NewAddress)
			if t.Address != old.Address && findTarget(g, t.Address) >= 0 {
				return nil, fmt.Errorf("%s has another target %s already", g.FQDN(), t.Address)
			}
		}
		set(&t.Alias, in.Alias)
		set(&t.Active, in.Active)
		set(&t.Priority, in.Priority)
		set(&t.Weight, in.Weight)
		set(&t.Schedule, in.Interval)
		set(&t.RequiredChecks, in.RequiredChecks)
		if in.HealthCheckIDs != nil {
			t.CheckIDs, t.CheckNames = *in.HealthCheckIDs, nil
			if in.RequiredChecks == nil {
				// "All" stays all, and the number never exceeds the checks.
				if n := max(1, int64(len(t.CheckIDs))); t.RequiredChecks > n || t.RequiredChecks == int64(len(old.CheckIDs)) {
					t.RequiredChecks = n
				}
			}
			if err := s.checkChecks(ctx, t.CheckIDs); err != nil {
				return nil, err
			}
		}
		if same(t, old) {
			return nil, errors.New("nothing to change: the target is like this already, or no setting was given")
		}
		if err := validTarget(t); err != nil {
			return nil, err
		}
		if err := s.api.ModifyTarget(ctx, g.FQDN(), old.Address, t); err != nil {
			return nil, changeError(err, "get_geohost")
		}
		return s.finish(ctx, g.FQDN(), g.NeedsCommit, in.Publish)
	})

	add(s, m, spec{
		name: "delete_target", title: "Delete target", kind: changes,
		description: "Delete a target from a geohost and publish it. The result has the geohost as it is now and the deleted target.",
	}, func(ctx context.Context, in deleteTargetInput) (any, error) {
		g, at, err := s.target(ctx, in.Geohost, in.Address)
		if err != nil {
			return nil, err
		}
		if err := s.api.DeleteTarget(ctx, g.FQDN(), g.Targets[at].Address); err != nil {
			return nil, changeError(err, "get_geohost")
		}
		now, err := s.finish(ctx, g.FQDN(), g.NeedsCommit, in.Publish)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deleted_target": viewTarget(g.Targets[at]), "geohost": now}, nil
	})
}

func findTarget(g *gslbme.Geohost, address string) int {
	return slices.IndexFunc(g.Targets, func(t gslbme.Target) bool { return t.Address == address })
}

func (s *service) target(ctx context.Context, geohost, address string) (*gslbme.Geohost, int, error) {
	g, err := s.geohost(ctx, geohost)
	if err != nil {
		return nil, 0, err
	}
	at := findTarget(g, clean(address))
	if at < 0 {
		var have []string
		for _, t := range g.Targets {
			have = append(have, t.Address)
		}
		return nil, 0, fmt.Errorf("%s has no target %q, its targets are: %s", g.FQDN(), address, strings.Join(have, ", "))
	}
	return g, at, nil
}
