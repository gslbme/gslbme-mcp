# Troubleshooting

First run `gslbme-mcp check` with the same environment variables as the client. It tests the address, the credentials and
`GSLBME_ZONES`. `LOG_LEVEL=debug` logs every API request on standard error; Claude Code and Claude Desktop keep that log.

| What you see | Why, and what to do |
|---|---|
| The client says that the server failed to start | Run `gslbme-mcp check` in a terminal, it prints the reason. Often the program is not in the `PATH` of the client: use its full path |
| `package cmd/gslbme-mcp is not in std` | Write `./cmd/gslbme-mcp`, with `./`, in the directory that has `go.mod` in it |
| `go: go.mod requires go >= 1.27.0` | Your Go is older. Install a [newer one](https://go.dev/dl/), or let Go fetch it with `GOTOOLCHAIN=auto` |
| Gemini CLI shows the server as disabled | The directory is not trusted, see [Gemini](../README.md#gemini) |
| A model in Ollama ignores the tools or invents answers | The context is too small or the model does not support tools, see [Ollama](../README.md#ollama) |
| HTTP 401 or 403 from the API | It is the API password that is needed, not the password of the console |
| `delete_zone` or `delete_geohost` is missing | They need `GSLBME_ACCESS=full` and a restart of the client, see [Configuration](configuration.md#access-levels) |
| "not one of the zones that this server may use" | The zone is not in `GSLBME_ZONES` |
| A result with `"published": false` | The change is saved and not live. The `note` says why. `commit_zone` or `commit_geohost` publishes everything that is pending |
| A hostname is refused as too long | See [Longest hostname](configuration.md#longest-hostname) |
| A change of a geohost is reported as not saved | Some versions of the API answer "Done" without saving. The server reads the geohost again to find out. Make the change in the console |
| 401 from `/mcp` | The `Authorization` header is missing, or the token is not the one in `GSLBME_MCP_TOKEN` |

## What the API does not offer

The server uses only the REST API v3.0. These things are done in the GSLB.me console:

- creating or changing health checks, alerts, georouting rules and graphs. The tools show them, without their secrets, and can assign health
  checks to targets and alerts to geohosts;
- DNSSEC keys, the DNS firewall and URL forwards;
- **whether a target is up right now.** The API does not say. The statistics show how often a target was the answer, which is not the same.

## Statistics

- The numbers are totals since the object was created. For a rate, ask for the same statistics twice and compare the two `as_of` times.
- Queries for a geohost are counted at the geohost and not at the zone.
- `get_graph` shows a development over time. The graph must exist: they are made in the console.
- The Prometheus endpoints of the API are not used, because they have a strict request limit that your monitoring may need.

## Behaviour worth knowing

- A hostname with a dot in it is taken as a full name, and the server adds the final dot that DNS needs. A single word such as `mail` means
  a name inside the zone.
- `update_zone` is refused while the zone has unpublished record changes, because the API would publish them as well.
- Records are saved one after another. If GSLB.me refuses one of them, the result says which ones were saved.
- A geohost has a name inside the zone. The zone itself and wildcards cannot be geohosts, and targets are IPv4 addresses or hostnames.
- The number of records, geohosts and targets depends on your plan. A third target can turn a free geohost into a paid one.
