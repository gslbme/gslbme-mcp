# Tools

This page is generated from the code by `make docs`. Do not edit it.

What a tool needs: **read** tools are always there, **write** tools with `GSLBME_ACCESS=write` (the default) or `full`,
and **full** tools only with `GSLBME_ACCESS=full`.

## Access level: read

### get_geohost

Show a geohost: algorithm, targets with their health checks, alerts, CDN offload and georouting rules. It does not say which targets are up.

| Argument | Type | Meaning |
|---|---|---|
| `geohost` | string, required | Full name of the geohost, such as www.example.com |

### get_geohost_statistics

DNS queries for a geohost by country, network (ASN) and provider, how often each target was the answer, and matches of the DNS firewall. Totals since creation, not rates.

| Argument | Type | Meaning |
|---|---|---|
| `geohost` | string, required | Full name of the geohost, such as www.example.com |
| `top` | integer | Entries in each list, busiest first, up to 500. Default 10 |

### get_graph

Show a reporting graph of a geohost as an image. Shows change over time, which the statistics do not.

| Argument | Type | Meaning |
|---|---|---|
| `geohost` | string, required | Full name of the geohost, such as www.example.com |
| `graph_id` | string, required | ID from list_graphs |

### get_traffic_overview

DNS queries of the whole account: the busiest zones and geohosts. Totals since each was created, not rates.

| Argument | Type | Meaning |
|---|---|---|
| `top` | integer | Entries in each list, busiest first, up to 500. Default 10 |

### get_zone

Show the settings of a zone: contact, TTL, DNSSEC, name servers, its geohosts, and whether it has unpublished changes. Use list_records for the records.

| Argument | Type | Meaning |
|---|---|---|
| `zone` | string, required | Zone name, such as example.com |

### get_zone_statistics

DNS queries for the records of a zone, by name and type, busiest first. Queries for geohosts are not included. Totals since creation, not rates.

| Argument | Type | Meaning |
|---|---|---|
| `zone` | string, required | Zone name, such as example.com |
| `top` | integer | Entries in each list, busiest first, up to 500. Default 10 |

### list_geohosts

List the geohosts of a zone with algorithm and targets, or of the whole account in short form.

| Argument | Type | Meaning |
|---|---|---|
| `zone` | string | Only this zone. Default: all zones |

### list_graphs

List the reporting graphs of a geohost that were defined in the GSLB.me console.

| Argument | Type | Meaning |
|---|---|---|
| `geohost` | string, required | Full name of the geohost, such as www.example.com |

### list_options

List what geohosts and targets can refer to: health_checks and alerts of the account (made in the GSLB.me console), balancing algorithms, or georouting countries.

| Argument | Type | Meaning |
|---|---|---|
| `kind` | string, required | What to list. One of `health_checks`, `alerts`, `algorithms`, `countries` |
| `search` | string | Only entries with this text |

### list_records

List or search the records of a zone, with the IDs that update_records and delete_records need. Geohosts are not records, see list_geohosts. "resolves_to" appears when a hostname has no final dot and is therefore a name inside the zone.

| Argument | Type | Meaning |
|---|---|---|
| `zone` | string, required | Zone name, such as example.com |
| `contains` | string | Only records with this text in the name or value, such as an IP address |
| `limit` | integer | Matches to return, up to 1000. Default 100 |
| `name` | string | Only this name, such as www or @ |
| `offset` | integer | Skip this many matches |
| `type` | string | Only this record type, such as MX |

### list_zones

List the DNS zones of the account with their number of records and total queries.

No arguments.

## Access level: write

### add_target

Add a target to a geohost and publish it. On some plans a third target turns a free geohost into a paid one: tell the user before adding it.

| Argument | Type | Meaning |
|---|---|---|
| `address` | string, required | IPv4 address or hostname |
| `geohost` | string, required | Full name of the geohost, such as www.example.com |
| `health_check_ids` | list of strings, required | IDs from list_options. Needed for failover |
| `active` | boolean | false takes the target out of service. Default true |
| `alias` | string | Label for people, letters, digits, dots and dashes |
| `check_interval` | integer | Seconds between health checks, 5 to 86400. Default 30 |
| `priority` | integer | 1 to 9999, lowest first, for the algorithm priority. Default 1 |
| `publish` | boolean | false saves without making it live. Default true |
| `required_checks` | integer | How many health checks must pass for the target to be up. Default: all of them |
| `weight` | integer | 1 to 99, share of the answers, for the algorithm weighted. Default 1 |

### commit_geohost

Publish all saved changes of a geohost and its targets, whoever made them. Only needed when a result said "published": false.

| Argument | Type | Meaning |
|---|---|---|
| `geohost` | string, required | Full name of the geohost, such as www.example.com |

### commit_zone

Publish all saved record changes of a zone, whoever made them. Only needed when a result said "published": false. Geohosts are published separately, with commit_geohost.

| Argument | Type | Meaning |
|---|---|---|
| `zone` | string, required | Zone name, such as example.com |

### create_geohost

Create a geohost, a load balanced hostname, with its targets, and publish it. The name must not have records yet. Algorithms: roundrobin takes turns, priority uses the lowest priority number that is up (active/passive), weighted shares by weight, proximity picks the nearest target, georouting follows the rules made in the console, any returns targets in any order.

| Argument | Type | Meaning |
|---|---|---|
| `name` | string, required | Name inside the zone, such as www. The zone itself and wildcards cannot be geohosts |
| `zone` | string, required | Zone of the geohost, such as example.com |
| `active` | boolean | Whether the geohost answers queries. Default true |
| `alert_ids` | list of strings | Alerts to send when a target goes up or down, IDs from list_options |
| `algorithm` | string | How to choose among the targets that are up. Default roundrobin. One of `roundrobin`, `priority`, `weighted`, `proximity`, `georouting`, `any` |
| `cdn_offload` | object | Send traffic to a CDN when too few targets are up |
| `cdn_offload.cname` | string, required | Hostname of the CDN |
| `cdn_offload.minimum_targets` | integer | Offload when fewer targets than this are up. Default 1 |
| `cdn_offload.percentage` | integer | Share of the traffic to offload, 1 to 100. Default 100 |
| `publish` | boolean | false saves without making it live. Default true |
| `replies` | integer | How many targets to answer with, 1 to 16. Default 1 |
| `targets` | list of objects | Targets to add at once |
| `targets[].address` | string, required | IPv4 address or hostname |
| `targets[].health_check_ids` | list of strings, required | IDs from list_options. Needed for failover |
| `targets[].active` | boolean | false takes the target out of service. Default true |
| `targets[].alias` | string | Label for people, letters, digits, dots and dashes |
| `targets[].check_interval` | integer | Seconds between health checks, 5 to 86400. Default 30 |
| `targets[].priority` | integer | 1 to 9999, lowest first, for the algorithm priority. Default 1 |
| `targets[].required_checks` | integer | How many health checks must pass for the target to be up. Default: all of them |
| `targets[].weight` | integer | 1 to 99, share of the answers, for the algorithm weighted. Default 1 |
| `ttl` | integer | 15 to 86400 seconds; low values make failover fast. Default 60 |

### create_records

Add records to a zone and publish them. Adding does not replace: a second A record for a name makes both addresses live. To change a record use update_records. Records that exist already are skipped.

| Argument | Type | Meaning |
|---|---|---|
| `records` | list of objects, required | Records to add |
| `records[].name` | string, required | Name inside the zone: www, @ for the zone itself, * for a wildcard |
| `records[].type` | string, required | A, AAAA, ALIAS, CAA, CERT, CNAME, LOC, MX, NS, OPENPGPKEY, RP, SPF, SRV, SSHFP, TLSA or TXT |
| `records[].value` | string, required | Value. MX: '10 mail.example.net.', SRV: '10 5 443 host.example.net.'. A hostname with a dot in it is taken as a full name; a single word such as mail is a name inside the zone |
| `records[].ttl` | integer | 30 to 86400 seconds. Default 300 |
| `zone` | string, required | Zone name, such as example.com |
| `publish` | boolean | false saves without making it live. Default true |

### create_zone

Create a zone. It is live at once, but the domain only uses it when its registrar points to the returned name servers.

| Argument | Type | Meaning |
|---|---|---|
| `contact_email` | string, required | E-mail address of the person responsible for the zone. Ask the user, do not invent it |
| `zone` | string, required | Zone name, such as example.com |
| `active` | boolean | Whether the zone answers queries. Default true |
| `ttl` | integer | SOA TTL in seconds, 5 to 86400. Default 3600 |
| `vanity_dns` | boolean | Use name servers ns1 and ns2 inside the zone itself. Default false |

### delete_records

Delete records by ID and publish. The result has the deleted records, so that they can be created again. Their query statistics are lost.

| Argument | Type | Meaning |
|---|---|---|
| `ids` | list of strings, required | IDs from list_records |
| `zone` | string, required | Zone name, such as example.com |
| `publish` | boolean | false saves without making it live. Default true |

### delete_target

Delete a target from a geohost and publish it. The result has the geohost as it is now and the deleted target.

| Argument | Type | Meaning |
|---|---|---|
| `address` | string, required | Address of the target to delete |
| `geohost` | string, required | Full name of the geohost, such as www.example.com |
| `publish` | boolean | false saves without making it live. Default true |

### update_geohost

Change settings of a geohost and publish it; fields that are left out stay as they are. Targets have their own tools. Algorithms: roundrobin takes turns, priority uses the lowest priority number that is up (active/passive), weighted shares by weight, proximity picks the nearest target, georouting follows the rules made in the console, any returns targets in any order.

| Argument | Type | Meaning |
|---|---|---|
| `geohost` | string, required | Full name of the geohost, such as www.example.com |
| `active` | boolean | false stops all answers for this name |
| `alert_ids` | list of strings | Replaces the list of alerts; an empty list removes all |
| `algorithm` | string | How to choose among the targets that are up. One of `roundrobin`, `priority`, `weighted`, `proximity`, `georouting`, `any` |
| `cdn_offload` | object | Switches CDN offload on with these settings |
| `cdn_offload.cname` | string, required | Hostname of the CDN |
| `cdn_offload.minimum_targets` | integer | Offload when fewer targets than this are up. Default 1 |
| `cdn_offload.percentage` | integer | Share of the traffic to offload, 1 to 100. Default 100 |
| `disable_cdn_offload` | boolean | true switches CDN offload off |
| `publish` | boolean | false saves without making it live. Default true |
| `replies` | integer | How many targets to answer with, 1 to 16 |
| `ttl` | integer | 15 to 86400 seconds |

### update_records

Change records in place, by ID, and publish them. The result has the records before and after.

| Argument | Type | Meaning |
|---|---|---|
| `records` | list of objects, required | Records to change; fields that are left out stay as they are |
| `records[].id` | string, required | ID from list_records |
| `records[].name` | string | New name inside the zone |
| `records[].ttl` | integer | New TTL, 30 to 86400 seconds |
| `records[].type` | string | New type |
| `records[].value` | string | New value |
| `zone` | string, required | Zone name, such as example.com |
| `publish` | boolean | false saves without making it live. Default true |

### update_target

Change a target of a geohost and publish it; fields that are left out stay as they are. To take a server out for maintenance set active to false instead of deleting it.

| Argument | Type | Meaning |
|---|---|---|
| `address` | string, required | Present address of the target |
| `geohost` | string, required | Full name of the geohost, such as www.example.com |
| `active` | boolean | false takes the target out of service, for example for maintenance; true puts it back |
| `alias` | string | New label; empty removes it |
| `check_interval` | integer | Seconds between health checks, 5 to 86400 |
| `health_check_ids` | list of strings | Replaces the list of health checks, IDs from list_options |
| `new_address` | string | New IPv4 address or hostname; the target keeps its place in georouting rules |
| `priority` | integer | 1 to 9999, lowest first |
| `publish` | boolean | false saves without making it live. Default true |
| `required_checks` | integer | How many health checks must pass |
| `weight` | integer | 1 to 99 |

### update_zone

Change settings of a zone; fields that are left out stay as they are. Live at once. Refused while the zone has unpublished record changes, because they would go live too.

| Argument | Type | Meaning |
|---|---|---|
| `zone` | string, required | Zone name, such as example.com |
| `active` | boolean | false stops all answers for the zone: every name in it goes offline |
| `contact_email` | string | New contact e-mail address |
| `ttl` | integer | SOA TTL in seconds, 5 to 86400 |
| `vanity_dns` | boolean | Use name servers ns1 and ns2 inside the zone itself. The registrar must be changed too |

## Access level: full

### delete_geohost

Delete a geohost with its targets, georouting rules, graphs and statistics. Immediate and cannot be undone: the name stops working. The result has the deleted settings.

| Argument | Type | Meaning |
|---|---|---|
| `confirm` | string, required | The full name again. Fill it in only after the user has confirmed the deletion of this geohost |
| `geohost` | string, required | Full name of the geohost to delete |

### delete_zone

Delete a zone with all its records, geohosts and statistics. Immediate, cannot be undone, and every name in the zone stops working. The result has the deleted records.

| Argument | Type | Meaning |
|---|---|---|
| `confirm` | string, required | The zone name again. Fill it in only after the user has confirmed the deletion of this zone |
| `zone` | string, required | Zone to delete |
