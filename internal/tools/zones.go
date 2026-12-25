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

type noInput struct{}

type zoneInput struct {
	Zone string `json:"zone" jsonschema:"Zone name, such as example.com"`
}

type zoneSummary struct {
	Zone     string `json:"zone"`
	Active   bool   `json:"active"`
	Records  int    `json:"records"`
	Requests int64  `json:"total_requests"`
}

type zoneView struct {
	Zone        string   `json:"zone"`
	Active      bool     `json:"active"`
	Contact     string   `json:"contact_email"`
	TTL         int64    `json:"ttl"`
	Serial      int64    `json:"serial"`
	DNSSEC      bool     `json:"dnssec"`
	VanityDNS   bool     `json:"vanity_dns"`
	Unpublished bool     `json:"unpublished_changes"`
	Records     int      `json:"records"`
	NameServers []string `json:"name_servers"`
	Geohosts    []string `json:"geohosts"`
	URLForwards []string `json:"url_forwards,omitempty"`
}

func viewZone(z *gslbme.Zone) zoneView {
	v := zoneView{
		Zone: z.Name, Active: z.Active, Contact: z.Contact, TTL: z.TTL, Serial: z.Serial, DNSSEC: z.DNSSEC,
		VanityDNS: z.VanityDNS, Unpublished: z.NeedsCommit, Records: len(z.Records), NameServers: []string{}, Geohosts: []string{},
	}
	for _, r := range z.Records {
		if r.Type == "NS" && r.Name == apex {
			v.NameServers = append(v.NameServers, absolute(r.Value, z.Name))
		}
	}
	for _, g := range z.Geohosts {
		v.Geohosts = append(v.Geohosts, g.FQDN())
	}
	for _, f := range z.URLForwards {
		v.URLForwards = append(v.URLForwards, absolute(f, z.Name))
	}
	return v
}

type createZoneInput struct {
	Zone      string `json:"zone" jsonschema:"Zone name, such as example.com"`
	Contact   string `json:"contact_email" jsonschema:"E-mail address of the person responsible for the zone. Ask the user, do not invent it"`
	Active    *bool  `json:"active,omitempty" jsonschema:"Whether the zone answers queries. Default true"`
	TTL       *int64 `json:"ttl,omitempty" jsonschema:"SOA TTL in seconds, 5 to 86400. Default 3600"`
	VanityDNS *bool  `json:"vanity_dns,omitempty" jsonschema:"Use name servers ns1 and ns2 inside the zone itself. Default false"`
}

type updateZoneInput struct {
	Zone      string  `json:"zone" jsonschema:"Zone name, such as example.com"`
	Contact   *string `json:"contact_email,omitempty" jsonschema:"New contact e-mail address"`
	Active    *bool   `json:"active,omitempty" jsonschema:"false stops all answers for the zone: every name in it goes offline"`
	TTL       *int64  `json:"ttl,omitempty" jsonschema:"SOA TTL in seconds, 5 to 86400"`
	VanityDNS *bool   `json:"vanity_dns,omitempty" jsonschema:"Use name servers ns1 and ns2 inside the zone itself. The registrar must be changed too"`
}

type deleteZoneInput struct {
	Zone    string `json:"zone" jsonschema:"Zone to delete"`
	Confirm string `json:"confirm" jsonschema:"The zone name again. Fill it in only after the user has confirmed the deletion of this zone"`
}

func checkZoneSettings(z *gslbme.Zone) error {
	if user, host, ok := strings.Cut(z.Contact, "@"); !ok || user == "" || !strings.Contains(host, ".") || strings.ContainsAny(z.Contact, " <>,") {
		return fmt.Errorf("contact_email %q is not an e-mail address", z.Contact)
	}
	return inRange("ttl", z.TTL, 5, maxTTL)
}

func (s *service) addZoneTools(m *mcp.Server) {
	add(s, m, spec{
		name: "list_zones", title: "List zones", kind: reads,
		description: "List the DNS zones of the account with their number of records and total queries.",
	}, func(ctx context.Context, _ noInput) (any, error) {
		all, err := s.api.StatsOfZones(ctx)
		if err != nil {
			return nil, err
		}
		out := []zoneSummary{}
		for _, z := range all {
			if s.allowed(z.Zone) == nil {
				out = append(out, zoneSummary{z.Zone, z.Active, z.Records, z.Requests})
			}
		}
		slices.SortFunc(out, func(a, b zoneSummary) int { return strings.Compare(a.Zone, b.Zone) })
		return map[string]any{"zones": out}, nil
	})

	add(s, m, spec{
		name: "get_zone", title: "Show zone", kind: reads,
		description: "Show the settings of a zone: contact, TTL, DNSSEC, name servers, its geohosts, and whether it has unpublished changes. Use list_records for the records.",
	}, func(ctx context.Context, in zoneInput) (any, error) {
		z, err := s.zone(ctx, in.Zone)
		if err != nil {
			return nil, err
		}
		return viewZone(z), nil
	})

	add(s, m, spec{
		name: "create_zone", title: "Create zone", kind: adds,
		description: "Create a zone. It is live at once, but the domain only uses it when its registrar points to the returned name servers.",
	}, func(ctx context.Context, in createZoneInput) (any, error) {
		z := &gslbme.Zone{Name: clean(in.Zone), Contact: strings.TrimSpace(in.Contact), Active: or(in.Active, true), TTL: or(in.TTL, 3600), VanityDNS: or(in.VanityDNS, false)}
		if err := errors.Join(checkZoneName(z.Name), checkZoneSettings(z)); err != nil {
			return nil, err
		}
		if err := s.allowed(z.Name); err != nil {
			return nil, err
		}
		if err := s.api.CreateZone(ctx, z); err != nil {
			return nil, changeError(err, "get_zone")
		}
		return s.showZone(ctx, z.Name)
	})

	add(s, m, spec{
		name: "update_zone", title: "Change zone settings", kind: changes,
		description: "Change settings of a zone; fields that are left out stay as they are. Live at once. Refused while the zone has unpublished record changes, because they would go live too.",
	}, func(ctx context.Context, in updateZoneInput) (any, error) {
		z, err := s.zone(ctx, in.Zone)
		if err != nil {
			return nil, err
		}
		if in.Contact == nil && in.Active == nil && in.TTL == nil && in.VanityDNS == nil {
			return nil, errors.New("nothing to change: give at least one setting")
		}
		if z.NeedsCommit {
			return nil, fmt.Errorf("the zone %s has unpublished record changes, and changing its settings would make them live. Nothing was changed. Publish them first with commit_zone, if the user agrees", z.Name)
		}
		set(&z.Contact, in.Contact)
		set(&z.Active, in.Active)
		set(&z.TTL, in.TTL)
		set(&z.VanityDNS, in.VanityDNS)
		if err := checkZoneSettings(z); err != nil {
			return nil, err
		}
		if err := s.api.ModifyZone(ctx, z); err != nil {
			return nil, changeError(err, "get_zone")
		}
		return s.showZone(ctx, z.Name)
	})

	add(s, m, spec{
		name: "delete_zone", title: "Delete zone", kind: destroys,
		description: "Delete a zone with all its records, geohosts and statistics. Immediate, cannot be undone, and every name in the zone stops working. The result has the deleted records.",
	}, func(ctx context.Context, in deleteZoneInput) (any, error) {
		if clean(in.Confirm) != clean(in.Zone) {
			return nil, errors.New("confirm must be the name of the zone. Ask the user to confirm the deletion first")
		}
		z, err := s.zone(ctx, in.Zone)
		if err != nil {
			return nil, err
		}
		if err := s.api.DeleteZone(ctx, z.Name); err != nil {
			return nil, changeError(err, "list_zones")
		}
		records := []recordView{}
		for _, r := range z.Records {
			if !r.ReadOnly {
				records = append(records, viewRecord(r, z.Name))
			}
		}
		geohosts := []geohostView{}
		for i := range z.Geohosts {
			geohosts = append(geohosts, viewGeohost(&z.Geohosts[i]))
		}
		return map[string]any{"deleted_zone": z.Name, "deleted_records": records, "deleted_geohosts": geohosts}, nil
	})

	add(s, m, spec{
		name: "commit_zone", title: "Publish zone", kind: publishes,
		description: "Publish all saved record changes of a zone, whoever made them. Only needed when a result said \"published\": false. Geohosts are published separately, with commit_geohost.",
	}, func(ctx context.Context, in zoneInput) (any, error) {
		z, err := s.zone(ctx, in.Zone)
		if err != nil {
			return nil, err
		}
		if err := s.api.CommitZone(ctx, z.Name); err != nil {
			return nil, err
		}
		return map[string]any{"zone": z.Name, "published": true, "had_unpublished_changes": z.NeedsCommit}, nil
	})
}

// showZone reads a zone after a change that has worked.
func (s *service) showZone(ctx context.Context, name string) (any, error) {
	z, err := s.api.GetZone(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("the change was made, but reading the zone afterwards failed: %w", err)
	}
	return viewZone(z), nil
}
