# Configuration

Everything is set with environment variables. All mistakes are reported together when the server starts.

| Variable | Default | Meaning |
|---|---|---|
| `GSLBME_USERNAME` | required | Username of the GSLB.me account |
| `GSLBME_PASSWORD` | required | API password, set in the GSLB.me console |
| `GSLBME_ACCESS` | `write` | `read`, `write` or `full`, see below |
| `GSLBME_ZONES` | all zones | Zones that the server may use, separated by commas |
| `GSLBME_API_URL` | `https://api.gslb.me/3.0` | Address of the API. Plain `http` is accepted only for this machine |
| `GSLBME_API_TIMEOUT` | `30s` | Time limit of one API request |
| `GSLBME_API_RATE_LIMIT` | `10` | API requests per second, `0` for no limit |
| `GSLBME_MAX_TARGET_LENGTH` | `63` | Longest hostname in a record, with its final dot, see below |
| `GSLBME_MCP_TOKEN` | | Token for `--http`, at least 32 characters |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. `debug` shows each API request |
| `LOG_FORMAT` | `text` | `text` or `json` |

`GSLBME_USERNAME_FILE`, `GSLBME_PASSWORD_FILE` and `GSLBME_MCP_TOKEN_FILE` read the value from a file instead, such as a Docker or
Kubernetes secret.

Logs go to standard error. They contain each change with its arguments, such as names and record values, but never the password or the token.

## Access levels

| Level | Tools |
|---|---|
| `read` | 11 tools that change nothing |
| `write` | 23 tools: also create and change zones, publish, and create, change and delete records, geohosts and targets, except the two below |
| `full` | 25 tools: also `delete_zone` and `delete_geohost`, which cannot be undone and need the name a second time |

A tool above the level is not offered and cannot be called.

## Longest hostname

Some versions of the GSLB.me API refuse hostnames of more than 63 characters as the value of a CNAME, MX, NS or SRV record, although DNS
allows 253. The server says so before it saves anything. When the API accepts longer names, raise `GSLBME_MAX_TARGET_LENGTH` to `255`.

## Command line

```
gslbme-mcp                          talk to one client on stdin and stdout
gslbme-mcp --http 127.0.0.1:8080    serve clients over HTTP, needs GSLBME_MCP_TOKEN
gslbme-mcp check                    test the credentials, list the zones, and exit
gslbme-mcp --version
```
