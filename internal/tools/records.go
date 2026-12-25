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

type recordView struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	TTL      int64  `json:"ttl"`
	ReadOnly bool   `json:"read_only,omitempty"`
	// ResolvesTo exposes a value that is relative to the zone, a common
	// mistake that is easy to overlook.
	ResolvesTo string `json:"resolves_to,omitempty"`
}

func viewRecord(r gslbme.Record, zone string) recordView {
	return recordView{r.ID, r.Name, r.Type, r.Value, r.TTL, r.ReadOnly, resolvesTo(r.Type, r.Value, zone)}
}

type listRecordsInput struct {
	Zone     string `json:"zone" jsonschema:"Zone name, such as example.com"`
	Name     string `json:"name,omitempty" jsonschema:"Only this name, such as www or @"`
	Type     string `json:"type,omitempty" jsonschema:"Only this record type, such as MX"`
	Contains string `json:"contains,omitempty" jsonschema:"Only records with this text in the name or value, such as an IP address"`
	Offset   int    `json:"offset,omitempty" jsonschema:"Skip this many matches"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Matches to return, up to 1000. Default 100"`
}

type newRecord struct {
	Name  string `json:"name" jsonschema:"Name inside the zone: www, @ for the zone itself, * for a wildcard"`
	Type  string `json:"type" jsonschema:"A, AAAA, ALIAS, CAA, CERT, CNAME, LOC, MX, NS, OPENPGPKEY, RP, SPF, SRV, SSHFP, TLSA or TXT"`
	Value string `json:"value" jsonschema:"Value. MX: '10 mail.example.net.', SRV: '10 5 443 host.example.net.'. A hostname with a dot in it is taken as a full name; a single word such as mail is a name inside the zone"`
	TTL   *int64 `json:"ttl,omitempty" jsonschema:"30 to 86400 seconds. Default 300"`
}

type createRecordsInput struct {
	Zone    string      `json:"zone" jsonschema:"Zone name, such as example.com"`
	Records []newRecord `json:"records" jsonschema:"Records to add"`
	Publish *bool       `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

type recordChange struct {
	ID    string  `json:"id" jsonschema:"ID from list_records"`
	Name  *string `json:"name,omitempty" jsonschema:"New name inside the zone"`
	Type  *string `json:"type,omitempty" jsonschema:"New type"`
	Value *string `json:"value,omitempty" jsonschema:"New value"`
	TTL   *int64  `json:"ttl,omitempty" jsonschema:"New TTL, 30 to 86400 seconds"`
}

type updateRecordsInput struct {
	Zone    string         `json:"zone" jsonschema:"Zone name, such as example.com"`
	Records []recordChange `json:"records" jsonschema:"Records to change; fields that are left out stay as they are"`
	Publish *bool          `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

type deleteRecordsInput struct {
	Zone    string   `json:"zone" jsonschema:"Zone name, such as example.com"`
	IDs     []string `json:"ids" jsonschema:"IDs from list_records"`
	Publish *bool    `json:"publish,omitempty" jsonschema:"false saves without making it live. Default true"`
}

func (s *service) addRecordTools(m *mcp.Server) {
	add(s, m, spec{
		name: "list_records", title: "List records", kind: reads,
		description: "List or search the records of a zone, with the IDs that update_records and delete_records need. Geohosts are not records, see list_geohosts. \"resolves_to\" appears when a hostname has no final dot and is therefore a name inside the zone.",
	}, s.listRecords)
	add(s, m, spec{
		name: "create_records", title: "Create records", kind: adds,
		description: "Add records to a zone and publish them. Adding does not replace: a second A record for a name makes both addresses live. To change a record use update_records. Records that exist already are skipped.",
	}, s.createRecords)
	add(s, m, spec{
		name: "update_records", title: "Change records", kind: changes,
		description: "Change records in place, by ID, and publish them. The result has the records before and after.",
	}, s.updateRecords)
	add(s, m, spec{
		name: "delete_records", title: "Delete records", kind: changes,
		description: "Delete records by ID and publish. The result has the deleted records, so that they can be created again. Their query statistics are lost.",
	}, s.deleteRecords)
}

func (s *service) listRecords(ctx context.Context, in listRecordsInput) (any, error) {
	z, err := s.zone(ctx, in.Zone)
	if err != nil {
		return nil, err
	}
	name, text := "", strings.ToLower(strings.TrimSpace(in.Contains))
	if in.Name != "" {
		name = relative(in.Name, z.Name)
	}
	match := []recordView{}
	for _, r := range z.Records {
		if (name == "" || r.Name == name) && (in.Type == "" || strings.EqualFold(r.Type, strings.TrimSpace(in.Type))) &&
			(strings.Contains(strings.ToLower(r.Name), text) || strings.Contains(strings.ToLower(r.Value), text)) {
			match = append(match, viewRecord(r, z.Name))
		}
	}
	slices.SortStableFunc(match, func(a, b recordView) int {
		return strings.Compare(a.Name+" "+a.Type, b.Name+" "+b.Type)
	})
	part, err := page(match, in.Offset, in.Limit, 100, 1000)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"zone": z.Name, "matches": len(match), "records": part, "unpublished_changes": z.NeedsCommit}
	if name != "" && len(match) == 0 {
		for _, g := range z.Geohosts {
			if g.Name == name {
				out["note"] = g.FQDN() + " is a geohost, use get_geohost"
			}
		}
	}
	return out, nil
}

// build checks a record and puts it in the form to store.
func (s *service) build(zone, name, rtype, v string, ttl int64) (gslbme.Record, error) {
	r := gslbme.Record{Name: relative(name, zone), Type: strings.ToUpper(strings.TrimSpace(rtype)), TTL: ttl}
	var err error
	r.Value, err = value(r.Type, v, s.maxHost)
	return r, errors.Join(checkName(r.Name, maxRecordName), err, inRange("ttl", ttl, minRecordTTL, maxTTL))
}

// conflict looks for combinations that DNS does not allow and that the API
// lets through, at one name of a zone as it would be after the change.
func conflict(z *gslbme.Zone, records []gslbme.Record, name string) error {
	total, cnames := 0, 0
	for _, r := range records {
		if r.Name == name {
			total++
			if r.Type == "CNAME" {
				cnames++
			}
		}
	}
	full := absolute(name, z.Name)
	switch {
	case total == 0:
		return nil
	case slices.ContainsFunc(z.Geohosts, func(g gslbme.Geohost) bool { return g.Name == name }):
		return fmt.Errorf("%s is a geohost and cannot have records too. Use the target tools to change where it points", full)
	case slices.Contains(z.URLForwards, name):
		return fmt.Errorf("%s is a URL forward and cannot have records too", full)
	case cnames > 0 && name == apex:
		return fmt.Errorf("a CNAME is not allowed at the zone itself (%s), use the type ALIAS", full)
	case cnames > 1:
		return fmt.Errorf("%s can have only one CNAME. To balance several hostnames, make it a geohost", full)
	case cnames == 1 && total > 1:
		return fmt.Errorf("%s would have a CNAME next to other records, which DNS does not allow. Change the existing record with update_records, or delete it first", full)
	}
	return nil
}

func equal(a, b gslbme.Record) bool {
	return a.Name == b.Name && a.Type == b.Type && comparisonKey(a.Type, a.Value) == comparisonKey(b.Type, b.Value)
}

func (s *service) createRecords(ctx context.Context, in createRecordsInput) (any, error) {
	if len(in.Records) == 0 {
		return nil, errors.New("records is empty")
	}
	z, err := s.zone(ctx, in.Zone)
	if err != nil {
		return nil, err
	}
	var fresh []gslbme.Record
	var errs []error
	existing := []recordView{}
	after := slices.Clone(z.Records)
	for i, n := range in.Records {
		r, err := s.build(z.Name, n.Name, n.Type, n.Value, or(n.TTL, 300))
		if err != nil {
			errs = append(errs, fmt.Errorf("record %d (%s %s): %w", i+1, n.Name, n.Type, err))
			continue
		}
		if at := slices.IndexFunc(after, func(o gslbme.Record) bool { return equal(o, r) }); at >= 0 {
			existing = append(existing, viewRecord(after[at], z.Name))
			continue
		}
		fresh, after = append(fresh, r), append(after, r)
	}
	for _, r := range fresh {
		errs = append(errs, conflict(z, after, r.Name))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("nothing was created:\n%w", err)
	}
	out := map[string]any{"zone": z.Name, "created": []recordView{}}
	if len(existing) > 0 {
		out["already_there"] = existing
	}
	if len(fresh) == 0 {
		out["note"] = "Nothing to do, all records exist already. To change a TTL use update_records."
		out["unpublished_changes"] = z.NeedsCommit
		return out, nil
	}
	if err := s.api.AddRecords(ctx, z.Name, fresh); err != nil {
		return nil, s.partial(z.Name, len(fresh), err)
	}
	p, err := s.publishZone(ctx, z, in.Publish)
	if err != nil {
		return nil, err
	}
	// The API does not return the IDs of new records.
	created := []recordView{}
	now, err := s.api.GetZone(ctx, z.Name)
	for _, r := range fresh {
		if err == nil {
			if at := slices.IndexFunc(now.Records, func(o gslbme.Record) bool { return equal(o, r) }); at >= 0 {
				r = now.Records[at]
			}
		}
		created = append(created, viewRecord(r, z.Name))
	}
	out["created"], out["published"] = created, p.Published
	if p.Note != "" {
		out["note"] = p.Note
	}
	return out, nil
}

// partial explains a failed request with several records: the API saves them
// one by one, and stops at the first that it refuses.
func (s *service) partial(zone string, n int, err error) error {
	if n == 1 || gslbme.IsUnauthorized(err) {
		return changeError(err, "list_records")
	}
	return fmt.Errorf("%w. Some of the %d records may have been changed before the error, and nothing was published: look with list_records before trying again in the zone %s", err, n, zone)
}

func (s *service) updateRecords(ctx context.Context, in updateRecordsInput) (any, error) {
	if len(in.Records) == 0 {
		return nil, errors.New("records is empty")
	}
	z, err := s.zone(ctx, in.Zone)
	if err != nil {
		return nil, err
	}
	var before, changed []gslbme.Record
	var touched []string
	var errs []error
	seen := map[string]bool{}
	after := slices.Clone(z.Records)
	for _, c := range in.Records {
		at, err := find(z, c.ID, seen)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		old := z.Records[at]
		r := old
		if c.Name != nil {
			r.Name = relative(*c.Name, z.Name)
			errs = append(errs, checkName(r.Name, maxRecordName))
		}
		if c.Type != nil {
			r.Type = strings.ToUpper(strings.TrimSpace(*c.Type))
		}
		if c.Value != nil || r.Type != old.Type {
			// An existing value is kept as it is, even if odd.
			r.Value, err = value(r.Type, or(c.Value, old.Value), s.maxHost)
			errs = append(errs, err)
		}
		if c.TTL != nil {
			r.TTL = *c.TTL
			errs = append(errs, inRange("ttl", r.TTL, minRecordTTL, maxTTL))
		}
		if r == old {
			continue
		}
		if r.Name != old.Name || r.Type != old.Type {
			touched = append(touched, r.Name)
		}
		after[at] = r
		before, changed = append(before, old), append(changed, r)
	}
	for _, name := range touched {
		errs = append(errs, conflict(z, after, name))
	}
	for _, r := range changed {
		n := 0
		for _, o := range after {
			if equal(o, r) {
				n++
			}
		}
		if n > 1 {
			errs = append(errs, fmt.Errorf("record %s would become identical to another record, delete it instead", r.ID))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("nothing was changed:\n%w", err)
	}
	if len(changed) == 0 {
		return map[string]any{"zone": z.Name, "note": "Nothing to do, the records are like this already.", "unpublished_changes": z.NeedsCommit}, nil
	}
	if err := s.api.ModifyRecords(ctx, z.Name, changed); err != nil {
		return nil, s.partial(z.Name, len(changed), err)
	}
	p, err := s.publishZone(ctx, z, in.Publish)
	if err != nil {
		return nil, err
	}
	return struct {
		Zone   string       `json:"zone"`
		Before []recordView `json:"before"`
		After  []recordView `json:"after"`
		publication
	}{z.Name, viewRecords(before, z.Name), viewRecords(changed, z.Name), p}, nil
}

func viewRecords(in []gslbme.Record, zone string) []recordView {
	out := make([]recordView, 0, len(in))
	for _, r := range in {
		out = append(out, viewRecord(r, zone))
	}
	return out
}

// find returns the position of a record that may be changed.
func find(z *gslbme.Zone, id string, seen map[string]bool) (int, error) {
	id = strings.TrimSpace(id)
	at := slices.IndexFunc(z.Records, func(r gslbme.Record) bool { return r.ID == id })
	switch {
	case id == "" || at < 0:
		return 0, fmt.Errorf("the zone %s has no record with ID %q, get the IDs from list_records", z.Name, id)
	case z.Records[at].ReadOnly:
		return 0, fmt.Errorf("record %s (%s %s) is managed by GSLB.me and cannot be changed", id, z.Records[at].Name, z.Records[at].Type)
	case seen[id]:
		return 0, fmt.Errorf("record %s is given twice", id)
	}
	seen[id] = true
	return at, nil
}

func (s *service) deleteRecords(ctx context.Context, in deleteRecordsInput) (any, error) {
	if len(in.IDs) == 0 {
		return nil, errors.New("ids is empty")
	}
	z, err := s.zone(ctx, in.Zone)
	if err != nil {
		return nil, err
	}
	var gone []gslbme.Record
	var errs []error
	seen := map[string]bool{}
	for _, id := range in.IDs {
		at, err := find(z, id, seen)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		gone = append(gone, z.Records[at])
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("nothing was deleted:\n%w", err)
	}
	if err := s.api.DeleteRecords(ctx, z.Name, gone); err != nil {
		return nil, s.partial(z.Name, len(gone), err)
	}
	p, err := s.publishZone(ctx, z, in.Publish)
	if err != nil {
		return nil, err
	}
	return struct {
		Zone    string       `json:"zone"`
		Deleted []recordView `json:"deleted"`
		publication
	}{z.Name, viewRecords(gone, z.Name), p}, nil
}
