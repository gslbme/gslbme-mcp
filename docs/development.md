# Development

```bash
make build     # bin/gslbme-mcp and bin/mock-api
make check     # linter and tests
make docs      # docs/tools.md from the code
make package VERSION=v1.2.3   # the files of a release, in dist/
```

## Layout

| Path | |
|---|---|
| `cmd/gslbme-mcp` | The program: stdio, `--http` and `check` |
| `cmd/mock-api` | A stand-in for the GSLB.me API, in memory |
| `internal/config` | Environment variables |
| `internal/gslbme` | Client for the REST API v3.0 |
| `internal/tools` | The tools: checks of the arguments, changes, publishing |
| `internal/httpserver` | MCP over HTTP with a token |
| `internal/mockapi` | The mock API, also used by the tests |
| `desktop/manifest.json` | The bundle for Claude Desktop |

It is built with the official [MCP SDK for Go](https://github.com/modelcontextprotocol/go-sdk).

To try it without an account, see [Test it](../README.md#3-test-it) in the README.

## Tests

The tests connect a real MCP client to the server and the server to the mock API, and look at what the API has published afterwards.

`TestLive` does the same against a real API. It creates a zone, works in it, and deletes it. It is skipped without these variables:

```bash
GSLBME_TEST_URL=https://api.gslb.me/3.0 GSLBME_TEST_ZONE=a-zone-that-does-not-exist.example \
GSLBME_USERNAME=... GSLBME_PASSWORD=... go test ./internal/tools -run TestLive -v
```

Use a test account: the zone counts for the plan while the test runs.

## Adding a tool

1. Add it in `internal/tools`, with `add` and the right `kind`. The kind decides the access level and what clients are told about it.
2. Write the descriptions for a model that knows nothing about GSLB.me: what it does, what goes live, what cannot be undone.
3. Add a test, also for what must be refused, then run `make docs` and add the tool to the table in `README.md`.

## Release

1. Move the entries under "Unreleased" in `CHANGELOG.md` to a new version.
2. `git tag -a v0.1.0 -m v0.1.0 && git push origin v0.1.0`

The workflow publishes the image at `ghcr.io/gslbme/gslbme-mcp`, and a release with the programs, the Claude Desktop bundles and their
checksums. After the first release, make the image public in the settings of the package.
