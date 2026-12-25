package tools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/gslbme"
)

type topInput struct {
	Top int `json:"top,omitempty" jsonschema:"Entries in each list, busiest first, up to 500. Default 10"`
}

type zoneStatsInput struct {
	Zone string `json:"zone" jsonschema:"Zone name, such as example.com"`
	topInput
}

type geohostStatsInput struct {
	Geohost string `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
	topInput
}

type graphInput struct {
	Geohost string `json:"geohost" jsonschema:"Full name of the geohost, such as www.example.com"`
	GraphID string `json:"graph_id" jsonschema:"ID from list_graphs"`
}

// ranking is the start of a list, and how long the whole list is.
type ranking struct {
	Total int `json:"total"`
	Top   any `json:"top"`
}

// rank sorts by a counter and keeps the first n entries.
func rank[T, V any](in []T, n int, count func(T) int64, view func(T) V) ranking {
	in = slices.Clone(in)
	slices.SortStableFunc(in, func(a, b T) int { return cmp.Compare(count(b), count(a)) })
	out := []V{}
	for _, v := range in[:min(n, len(in))] {
		out = append(out, view(v))
	}
	return ranking{Total: len(in), Top: out}
}

func (t topInput) n() (int, error) {
	switch {
	case t.Top < 0 || t.Top > 500:
		return 0, errors.New("top must be between 1 and 500")
	case t.Top == 0:
		return 10, nil
	}
	return t.Top, nil
}

func (s *service) stamp() string { return s.now().UTC().Format(time.RFC3339) }

func (s *service) addStatsTools(m *mcp.Server) {
	add(s, m, spec{
		name: "get_traffic_overview", title: "Traffic overview", kind: reads,
		description: "DNS queries of the whole account: the busiest zones and geohosts. Totals since each was created, not rates.",
	}, s.overview)
	add(s, m, spec{
		name: "get_zone_statistics", title: "Zone statistics", kind: reads,
		description: "DNS queries for the records of a zone, by name and type, busiest first. Queries for geohosts are not included. Totals since creation, not rates.",
	}, s.zoneStats)
	add(s, m, spec{
		name: "get_geohost_statistics", title: "Geohost statistics", kind: reads,
		description: "DNS queries for a geohost by country, network (ASN) and provider, how often each target was the answer, and matches of the DNS firewall. Totals since creation, not rates.",
	}, s.geohostStats)
	add(s, m, spec{
		name: "list_graphs", title: "List graphs", kind: reads,
		description: "List the reporting graphs of a geohost that were defined in the GSLB.me console.",
	}, func(ctx context.Context, in geohostInput) (any, error) {
		g, err := s.geohost(ctx, in.Geohost)
		if err != nil {
			return nil, err
		}
		all, err := s.api.ListGraphs(ctx, g.FQDN())
		if err != nil {
			return nil, err
		}
		out := []option{}
		for _, v := range all {
			out = append(out, option(v))
		}
		return map[string]any{"geohost": g.FQDN(), "graphs": out}, nil
	})
	add(s, m, spec{
		name: "get_graph", title: "Show graph", kind: reads,
		description: "Show a reporting graph of a geohost as an image. Shows change over time, which the statistics do not.",
	}, func(ctx context.Context, in graphInput) (any, error) {
		// The API answers other text with an internal error.
		if _, err := strconv.ParseInt(in.GraphID, 10, 32); err != nil {
			return nil, fmt.Errorf("%q is not the ID of a graph, get the IDs from list_graphs", in.GraphID)
		}
		g, err := s.geohost(ctx, in.Geohost)
		if err != nil {
			return nil, err
		}
		png, err := s.api.GetGraph(ctx, g.FQDN(), in.GraphID)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: "Graph " + in.GraphID + " of " + g.FQDN()},
			&mcp.ImageContent{Data: png, MIMEType: "image/png"},
		}}, nil
	})
}

func (s *service) overview(ctx context.Context, in topInput) (any, error) {
	n, err := in.n()
	if err != nil {
		return nil, err
	}
	zones, err := s.api.StatsOfZones(ctx)
	if err != nil {
		return nil, err
	}
	geohosts, err := s.api.StatsOfGeohosts(ctx)
	if err != nil {
		return nil, err
	}
	if len(s.zones) > 0 {
		var names []string
		for _, name := range s.zones {
			z, err := s.zone(ctx, name)
			if err != nil {
				return nil, err
			}
			for _, g := range z.Geohosts {
				names = append(names, g.FQDN())
			}
		}
		zones = slices.DeleteFunc(zones, func(z gslbme.ZoneStats) bool { return s.allowed(z.Zone) != nil })
		geohosts = slices.DeleteFunc(geohosts, func(g gslbme.GeohostStats) bool { return !slices.Contains(names, g.Name) })
	}
	type entry struct {
		Name     string `json:"name"`
		Active   bool   `json:"active"`
		Requests int64  `json:"total_requests"`
	}
	var inZones, inGeohosts int64
	for _, z := range zones {
		inZones += z.Requests
	}
	for _, g := range geohosts {
		inGeohosts += g.Requests
	}
	return map[string]any{
		"as_of":            s.stamp(),
		"zone_requests":    inZones,
		"geohost_requests": inGeohosts,
		"zones": rank(zones, n, func(z gslbme.ZoneStats) int64 { return z.Requests },
			func(z gslbme.ZoneStats) entry { return entry{z.Zone, z.Active, z.Requests} }),
		"geohosts": rank(geohosts, n, func(g gslbme.GeohostStats) int64 { return g.Requests },
			func(g gslbme.GeohostStats) entry { return entry{g.Name, g.Active, g.Requests} }),
	}, nil
}

func (s *service) zoneStats(ctx context.Context, in zoneStatsInput) (any, error) {
	n, err := in.n()
	if err != nil {
		return nil, err
	}
	name := clean(in.Zone)
	if err := s.allowed(name); err != nil {
		return nil, err
	}
	z, err := s.api.StatsOfZone(ctx, name)
	if gslbme.IsNotFound(err) {
		return nil, fmt.Errorf("there is no zone %s in this account, list_zones shows the zones", name)
	}
	if err != nil {
		return nil, err
	}
	type entry struct {
		Name     string           `json:"name"`
		Requests int64            `json:"total_requests"`
		Types    map[string]int64 `json:"by_type"`
	}
	return map[string]any{
		"as_of": s.stamp(), "zone": strings.ToLower(z.Zone), "active": z.Active, "records": z.Records, "total_requests": z.Requests,
		"names": rank(z.Names, n, func(r gslbme.RecordStats) int64 { return r.Requests }, func(r gslbme.RecordStats) entry {
			e := entry{r.Name, r.Requests, map[string]int64{}}
			for _, t := range r.Types {
				e.Types[t.Type] += t.Requests
			}
			return e
		}),
	}, nil
}

func (s *service) geohostStats(ctx context.Context, in geohostStatsInput) (any, error) {
	n, err := in.n()
	if err != nil {
		return nil, err
	}
	name := clean(in.Geohost)
	if len(s.zones) > 0 {
		// Only the configuration says to which zone a geohost belongs.
		if _, err := s.geohost(ctx, name); err != nil {
			return nil, err
		}
	}
	g, err := s.api.StatsOfGeohost(ctx, name)
	if gslbme.IsNotFound(err) {
		return nil, fmt.Errorf("there is no geohost %s in this account, list_geohosts shows the geohosts", name)
	}
	if err != nil {
		return nil, err
	}
	type target struct {
		Address   string  `json:"address"`
		Alias     string  `json:"alias,omitempty"`
		Responses int64   `json:"total_responses"`
		Percent   float64 `json:"percent"`
	}
	type source struct {
		Name     string  `json:"name"`
		Code     string  `json:"country_code,omitempty"`
		Provider string  `json:"provider,omitempty"`
		Requests int64   `json:"total_requests"`
		Percent  float64 `json:"percent"`
	}
	sources := func(in []gslbme.SourceStats) ranking {
		return rank(in, n, func(v gslbme.SourceStats) int64 { return v.Requests },
			func(v gslbme.SourceStats) source { return source{v.Name, v.CountryCode, v.ISP, v.Requests, v.Percent} })
	}
	out := map[string]any{
		"as_of": s.stamp(), "geohost": strings.ToLower(g.Name), "active": g.Active,
		"total_requests": g.Requests, "total_responses": g.Responses,
		"targets": rank(g.ByTarget, n, func(v gslbme.TargetStats) int64 { return v.Responses },
			func(v gslbme.TargetStats) target { return target{v.Address, v.Alias, v.Responses, v.Percent} }),
		"countries": sources(g.ByCountry), "networks": sources(g.ByASN), "providers": sources(g.ByISP),
	}
	if g.Firewall {
		type list struct {
			Type    string `json:"type"`
			List    string `json:"list"`
			Subnet  string `json:"subnet"`
			Matches int64  `json:"matches"`
		}
		type reputation struct {
			Reputation string `json:"reputation"`
			Country    string `json:"country"`
			Matches    int64  `json:"matches"`
		}
		out["firewall_lists"] = rank(g.ByFwPolicy, n, func(v gslbme.FirewallStats) int64 { return v.Matches },
			func(v gslbme.FirewallStats) list { return list(v) })
		out["firewall_reputation"] = rank(g.ByReputation, n, func(v gslbme.ReputationStats) int64 { return v.Matches },
			func(v gslbme.ReputationStats) reputation { return reputation{v.Reputation, v.Country, v.Matches} })
	}
	return out, nil
}
