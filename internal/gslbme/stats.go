package gslbme

import (
	"bytes"
	"context"
	"errors"
	"strings"
)

// Statistics are plain JSON with numbers, unlike the configuration methods.
// All counters are totals since the object was created.

// ZoneStats are the queries for a zone.
type ZoneStats struct {
	Zone     string            `json:"zoneName"`
	Active   bool              `json:"active"`
	Records  int               `json:"records"`
	Requests int64             `json:"totalRequests"`
	Names    list[RecordStats] `json:"rrsets"`
}

// RecordStats are the queries for one name of a zone.
type RecordStats struct {
	Name     string `json:"recordName"`
	Requests int64  `json:"totalRequests"`
	Types    list[struct {
		Type     string `json:"recordType"`
		Requests int64  `json:"totalRequests"`
	}] `json:"recordTypes"`
}

// GeohostStats are the queries for a geohost and its answers.
type GeohostStats struct {
	Name         string                `json:"geohostName"`
	Active       bool                  `json:"active"`
	Targets      int                   `json:"targets"`
	Firewall     bool                  `json:"dnsFirewallActive"`
	Requests     int64                 `json:"totalRequests"`
	Responses    int64                 `json:"totalResponses"`
	ByTarget     list[TargetStats]     `json:"byTarget"`
	ByCountry    list[SourceStats]     `json:"byCountry"`
	ByASN        list[SourceStats]     `json:"byASN"`
	ByISP        list[SourceStats]     `json:"byISP"`
	ByFwPolicy   list[FirewallStats]   `json:"byFwPolicy"`
	ByReputation list[ReputationStats] `json:"byFwReputation"`
}

// TargetStats says how often a target was given as answer.
type TargetStats struct {
	Address   string  `json:"address"`
	Alias     string  `json:"alias"`
	Responses int64   `json:"totalResponses"`
	Percent   float64 `json:"percentageResponses"`
}

// SourceStats are the queries from a country, autonomous system or provider.
type SourceStats struct {
	Name        string  `json:"name"`
	CountryCode string  `json:"countryCode"`
	ISP         string  `json:"isp"`
	Requests    int64   `json:"totalRequests"`
	Percent     float64 `json:"percentageRequests"`
}

// FirewallStats are the matches of a list of the DNS firewall.
type FirewallStats struct {
	Type    string `json:"type"`
	List    string `json:"fwList"`
	Subnet  string `json:"subnet"`
	Matches int64  `json:"matches"`
}

// ReputationStats are the matches of a reputation category.
type ReputationStats struct {
	CountryCode string `json:"countryCode"`
	Country     string `json:"countryName"`
	Reputation  string `json:"reputation"`
	Matches     int64  `json:"matches"`
}

// StatsOfZone returns the statistics of one zone.
func (c *Client) StatsOfZone(ctx context.Context, zone string) (*ZoneStats, error) {
	var r ZoneStats
	if err := c.get(ctx, "zone_stats", path("statistics", "zone", zone), &r); err != nil {
		return nil, err
	}
	if r.Zone == "" {
		return nil, errors.New("GSLB.me API: statistics of zone " + zone + ": unexpected answer")
	}
	return &r, nil
}

// StatsOfZones returns the statistics of all zones. The API has no method to
// list zones, so this is also how their names are found.
func (c *Client) StatsOfZones(ctx context.Context) ([]ZoneStats, error) {
	var r struct {
		Zones list[ZoneStats] `json:"zones"`
	}
	if err := c.get(ctx, "all_zone_stats", "/statistics/zones", &r); err != nil {
		return nil, err
	}
	for i := range r.Zones {
		r.Zones[i].Zone = strings.ToLower(r.Zones[i].Zone)
	}
	return r.Zones, nil
}

// StatsOfGeohost returns the statistics of one geohost.
func (c *Client) StatsOfGeohost(ctx context.Context, fqdn string) (*GeohostStats, error) {
	var r GeohostStats
	if err := c.get(ctx, "geohost_stats", path("statistics", "geohost", fqdn), &r); err != nil {
		return nil, err
	}
	if r.Name == "" {
		return nil, errors.New("GSLB.me API: statistics of geohost " + fqdn + ": unexpected answer")
	}
	return &r, nil
}

// StatsOfGeohosts returns the statistics of all geohosts.
func (c *Client) StatsOfGeohosts(ctx context.Context) ([]GeohostStats, error) {
	var r struct {
		Geohosts list[GeohostStats] `json:"geohosts"`
	}
	if err := c.get(ctx, "all_geohost_stats", "/statistics/geohosts", &r); err != nil {
		return nil, err
	}
	for i := range r.Geohosts {
		r.Geohosts[i].Name = strings.ToLower(r.Geohosts[i].Name)
	}
	return r.Geohosts, nil
}

// ListGraphs returns the reporting graphs of a geohost.
func (c *Client) ListGraphs(ctx context.Context, fqdn string) ([]Graph, error) {
	var r struct {
		Graph list[struct {
			ID   text `json:"id"`
			Name text `json:"name"`
			Bean *struct {
				ID   text `json:"id"`
				Name text `json:"name"`
			} `json:"beanGeohostGraph"`
		}] `json:"graph"`
	}
	if err := c.get(ctx, "list_graphs", path("reporting", fqdn), &r); err != nil {
		return nil, err
	}
	out := make([]Graph, 0, len(r.Graph))
	for _, g := range r.Graph {
		v := Graph{ID: string(g.ID), Name: string(g.Name)}
		if v.ID == "" && g.Bean != nil {
			v = Graph{ID: string(g.Bean.ID), Name: string(g.Bean.Name)}
		}
		out = append(out, v)
	}
	return out, nil
}

// GetGraph returns a reporting graph as a PNG image.
func (c *Client) GetGraph(ctx context.Context, fqdn, id string) ([]byte, error) {
	b, err := c.read(ctx, "get_graph", path("reporting", fqdn, id))
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, errors.New("GSLB.me API: graph " + id + " of geohost " + fqdn + ": the answer is not a PNG image")
	}
	return b, nil
}
