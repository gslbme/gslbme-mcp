# Server over HTTP

One server for a team, or for a client that cannot start programs:

```bash
export GSLBME_MCP_TOKEN=$(openssl rand -hex 32)
gslbme-mcp --http 127.0.0.1:8080
```

| Path | |
|---|---|
| `/mcp` | MCP over streamable HTTP. Needs `Authorization: Bearer <GSLBME_MCP_TOKEN>` |
| `/healthz` | Answers `ok`, without a token, for a load balancer or container platform |

The server keeps no sessions, so you can restart it or run several behind a load balancer. With several, changes are still one at a time
within each of them only.

> [!IMPORTANT]
> The server does not encrypt. Outside your own machine, put it behind a reverse proxy with HTTPS. Whoever has the token acts with the
> GSLB.me account of the server, and all users look the same to GSLB.me.

[`examples/compose.yaml`](../examples/compose.yaml) runs it with Docker Compose behind Caddy, which obtains the certificate. Until the
image is published, replace its `image:` line with `build: ..` to build it from these files.

## Connect a client

Claude Code:

```bash
claude mcp add --transport http gslbme https://mcp.example.com/mcp --header "Authorization: Bearer $GSLBME_MCP_TOKEN"
```

Or in `.mcp.json`, with the token from the environment of each person:

```json
{
  "mcpServers": {
    "gslbme": {
      "type": "http",
      "url": "https://mcp.example.com/mcp",
      "headers": { "Authorization": "Bearer ${GSLBME_MCP_TOKEN}" }
    }
  }
}
```

Gemini CLI:

```bash
gemini mcp add --scope user --transport http --header "Authorization: Bearer $GSLBME_MCP_TOKEN" gslbme https://mcp.example.com/mcp
```

ChatGPT desktop app and Codex, which read the token from the environment each time they start:

```bash
codex mcp add gslbme --url https://mcp.example.com/mcp --bearer-token-env-var GSLBME_MCP_TOKEN
```

ollmcp, in the file for `--servers-json`:

```json
{
  "mcpServers": {
    "gslbme": {
      "type": "streamable_http",
      "url": "https://mcp.example.com/mcp",
      "headers": { "Authorization": "Bearer the-token" }
    }
  }
}
```

A client that can only sign in with OAuth cannot connect directly, because the server has no OAuth. Put a proxy that offers it in front.

## Different rights for different people

Run two servers with different tokens and `GSLBME_ACCESS`, for example `read` for everybody and `write` for the DNS team.
