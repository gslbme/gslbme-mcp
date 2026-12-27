[![M8ven Score](https://m8ven.ai/badge/mcp/gslbme-gslbme-mcp-uaxsjs?v=c0137bc5a0e75a0aa77a13ec05adb28a)](https://m8ven.ai/mcp/gslbme-gslbme-mcp-uaxsjs?s=readme)
[![GSLB.me: DNS, GeoDNS and Global Load Balancing MCP on mcprush](https://mcprush.com/badge/gslb-me-dns-geodns-and-global-load-balancing-mcp/score.svg?theme=light)](https://mcprush.com/to/gslb-me-dns-geodns-and-global-load-balancing-mcp?ref=badge)

# MCP server for GSLB.me

Manage your [GSLB.me](https://www.gslb.me) DNS by talking to an AI assistant: zones, records, geohosts and targets, with their statistics.
It covers DNS management, global server load balancing (GSLB), GeoDNS and failover between servers.

This is a server for the [Model Context Protocol](https://modelcontextprotocol.io), so it works with Claude, Gemini,
ChatGPT, local models in Ollama, Cursor, VS Code and other MCP clients. It uses only the [GSLB.me REST API v3.0](https://docs.gslb.me/api-v3/).

```mermaid
flowchart LR
  C["MCP client<br/>(Claude, Gemini, ChatGPT, ollmcp)"] <-->|stdio or HTTP| S[gslbme-mcp]
  S -->|HTTPS| A["GSLB.me REST API v3.0"]
  A --> N["GSLB.me name servers"]
```

Things you can ask:

- "Point `www.example.com` to 192.0.2.10 with a TTL of five minutes."
- "Which records in example.com still use the old address 198.51.100.7?"
- "Make `app.example.com` a geohost with these two servers, the first one active and the second as backup."
- "Take the Frankfurt target out of service for maintenance."
- "Which countries do the queries for `app.example.com` come from, and how are the answers shared among the targets?"

Start here: [build it](#1-build-it), [store the password](#2-store-the-password), [test it](#3-test-it), then connect
[Claude](#claude), [Gemini](#gemini), [ChatGPT](#chatgpt) or [Ollama](#ollama).

## 1. Build it

You need [Go](https://go.dev/dl/) 1.27.0 or later (`go version` shows yours) and the files of this repository. A copy on your disk is
enough: you do not need access to GitHub. The first build downloads the libraries from the Go module proxy, so it needs the internet.

```bash
unzip gslbme-mcp.zip      # or: git clone https://github.com/gslbme/gslbme-mcp
cd gslbme-mcp             # the directory with go.mod in it
go build -o bin/gslbme-mcp ./cmd/gslbme-mcp
./bin/gslbme-mcp --version
```

On Windows, in PowerShell: `go build -o bin\gslbme-mcp.exe .\cmd\gslbme-mcp`

The result is one file that needs nothing else. Put it where you like, for example:

```bash
sudo install -m 755 bin/gslbme-mcp /usr/local/bin/gslbme-mcp
```

| Instead | Command |
|---|---|
| Install in the Go directory (`$(go env GOPATH)/bin`) | `go install ./cmd/gslbme-mcp` |
| Build the mock API too, with the version from git | `make build` |
| Container image | `docker build -t gslbme-mcp .` |

> [!NOTE]
> The `./` matters. `go install cmd/gslbme-mcp` answers `package cmd/gslbme-mcp is not in std`, because Go then looks in its own library.

## 2. Store the password

You need your GSLB.me username and the **API password**, which is set in the GSLB.me console. Keep the password in a file that only you can
read. The examples below refer to it, so that it is in no configuration file:

```bash
mkdir -p ~/.config/gslbme
(umask 077; read -rsp 'API password: ' p; printf %s "$p" > ~/.config/gslbme/password)
```

On Windows, or if you prefer, put the password itself in `GSLBME_PASSWORD` instead of using `GSLBME_PASSWORD_FILE`.

## 3. Test it

```bash
export GSLBME_USERNAME='you@example.com' GSLBME_PASSWORD_FILE="$HOME/.config/gslbme/password"
gslbme-mcp check
```

This lists your zones, or says what is wrong. Fix that first: a client only tells you that the server did not start.

**No account at hand?** The repository has a mock API, which keeps everything in memory:

```bash
make demo      # in one terminal, in the directory of the repository

# in another one:
export GSLBME_API_URL=http://127.0.0.1:9090/3.0 GSLBME_USERNAME=demo@example.com GSLBME_PASSWORD=demo
bin/gslbme-mcp check
npx @modelcontextprotocol/inspector bin/gslbme-mcp      # a web page to call the tools by hand, needs Node.js
```

To use a client with the mock API, give it the same three variables.

## 4. Connect it

In all examples, replace `you@example.com`, `/home/you` and, if you put the program somewhere else, `/usr/local/bin/gslbme-mcp`. Always use
full paths: `~` and `$HOME` do not work in most of these files. `GSLBME_ACCESS` is `read`, `write` or `full`, see [Safety](#safety).

| | Runs the program on your computer | Web and phone |
|---|---|---|
| **Claude** | Claude Code, Claude Desktop | needs a [server over HTTP](docs/remote.md) and a sign-in, see [Clients](docs/clients.md#claude-on-the-web) |
| **Gemini** | Gemini CLI | needs a server over HTTP with OAuth, see [Clients](docs/clients.md#gemini-app) |
| **ChatGPT** | ChatGPT desktop app, Codex | through an OpenAI tunnel, see [ChatGPT](#chatgpt) |
| **Ollama** | ollmcp, or Claude Code with a local model | |

### Claude

**Claude Code:**

```bash
claude mcp add --scope user \
  --env GSLBME_USERNAME=you@example.com \
  --env GSLBME_PASSWORD_FILE=/home/you/.config/gslbme/password \
  --env GSLBME_ACCESS=write \
  --transport stdio gslbme -- /usr/local/bin/gslbme-mcp
```

Start `claude` and type `/mcp` to see whether it is connected.

**Claude Desktop:** open Settings, Developer, Edit Config, add this to `claude_desktop_config.json`, and restart Claude Desktop:

```json
{
  "mcpServers": {
    "gslbme": {
      "command": "/usr/local/bin/gslbme-mcp",
      "env": {
        "GSLBME_USERNAME": "you@example.com",
        "GSLBME_PASSWORD_FILE": "/home/you/.config/gslbme/password",
        "GSLBME_ACCESS": "write"
      }
    }
  }
}
```

### Gemini

**Gemini CLI:**

```bash
gemini mcp add --scope user \
  -e GSLBME_USERNAME=you@example.com \
  -e GSLBME_PASSWORD_FILE=/home/you/.config/gslbme/password \
  -e GSLBME_ACCESS=write \
  gslbme /usr/local/bin/gslbme-mcp
```

Or write the `mcpServers` block shown for Claude Desktop to `~/.gemini/settings.json`; the format is the same.

Start `gemini` and type `/mcp`. If the server is shown as disabled, the directory is not trusted: Gemini CLI starts MCP servers only in
directories that you trust, so trust it with `/permissions` or start in another one.

### ChatGPT

**ChatGPT desktop app and Codex** share one configuration. In the app: Settings, MCP servers, Add server, STDIO. Or on the command line:

```bash
codex mcp add gslbme \
  --env GSLBME_USERNAME=you@example.com \
  --env GSLBME_PASSWORD_FILE=/home/you/.config/gslbme/password \
  --env GSLBME_ACCESS=write \
  -- /usr/local/bin/gslbme-mcp
```

Both write this to `~/.codex/config.toml`:

```toml
[mcp_servers.gslbme]
command = "/usr/local/bin/gslbme-mcp"
default_tools_approval_mode = "writes"   # ask before each change; add this line yourself

[mcp_servers.gslbme.env]
GSLBME_USERNAME = "you@example.com"
GSLBME_PASSWORD_FILE = "/home/you/.config/gslbme/password"
GSLBME_ACCESS = "write"
```

**ChatGPT on the web** cannot start a program on your computer. OpenAI's
[Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels) connects the two, without opening a port. Create a
tunnel and a key in the OpenAI Platform settings, install `tunnel-client`, and run:

```bash
export CONTROL_PLANE_API_KEY=...      # the key, with the permissions Tunnels Read and Use
tunnel-client init --sample sample_mcp_stdio_local --profile gslbme --tunnel-id tunnel_... \
  --mcp-command "/usr/bin/env GSLBME_USERNAME=you@example.com GSLBME_PASSWORD_FILE=/home/you/.config/gslbme/password /usr/local/bin/gslbme-mcp"
tunnel-client doctor --profile gslbme --explain
tunnel-client run --profile gslbme    # keep it running
```

Then, in ChatGPT: [Plugins](https://chatgpt.com/plugins), plus button, Add custom MCP server, Connection: Tunnel, your tunnel,
No authentication, Create as a plugin. Whether you see this depends on your plan and, in a company, on the administrator.

### Ollama

Ollama runs the model and does not speak MCP itself, so a client goes in between. The model must support tools, such as `qwen3`, and needs
room for the tool descriptions. With less than 24 GiB of graphics memory, Ollama uses a context of only 4096 tokens, which is too small.
Set at least 16384 in the settings of the Ollama app, or when you start the server yourself:

```bash
OLLAMA_CONTEXT_LENGTH=16384 ollama serve
ollama pull qwen3
```

**ollmcp** is a [chat client for Ollama with MCP](https://pypi.org/project/mcp-client-for-ollama/) in the terminal. Edit
[`examples/ollmcp.json`](examples/ollmcp.json) and run:

```bash
uv tool install ollmcp      # or: pip install ollmcp
ollmcp --servers-json examples/ollmcp.json --model qwen3
```

It asks before each tool call. The example uses `GSLBME_ACCESS=read`: that is 11 tools instead of 23, which small models handle better,
and they make more mistakes than large ones. Look at each change before you allow it.

**Claude Code with a local model:** add the server to Claude Code [as above](#claude), then run `ollama launch claude` and choose the model.
Ollama recommends a context of 64k or more for it.

[Clients](docs/clients.md) has more: Cursor, VS Code, Docker, a configuration to share, and the web versions.

## Try it

> Give me an overview of my GSLB.me account: which zones and geohosts get the most queries?

> In example.com, create a geohost called app with two targets: 192.0.2.10 as the active server and 192.0.2.20 as the backup. Use a health
> check on port 443 if I have one, and a TTL of 30 seconds. Show me the settings before you create it.

## Tools

| | Read | Change | Delete completely (`GSLBME_ACCESS=full`) |
|---|---|---|---|
| Zones | `list_zones` `get_zone` | `create_zone` `update_zone` `commit_zone` | `delete_zone` |
| Records | `list_records` | `create_records` `update_records` `delete_records` | |
| Geohosts | `list_geohosts` `get_geohost` `list_options` | `create_geohost` `update_geohost` `commit_geohost` | `delete_geohost` |
| Targets | (in `get_geohost`) | `add_target` `update_target` `delete_target` | |
| Statistics | `get_traffic_overview` `get_zone_statistics` `get_geohost_statistics` `list_graphs` `get_graph` | | |

[Tools](docs/tools.md) describes all of them with their arguments.

## Safety

An assistant can misunderstand, and DNS mistakes are visible to everybody. You decide how far it can go:

| `GSLBME_ACCESS` | The assistant can |
|---|---|
| `read` | look at everything, change nothing |
| `write` (default) | also create and change zones, and create, change and delete records and targets |
| `full` | also delete whole zones and geohosts |

**No `delete_zone` or `delete_geohost`?** They are there only with `GSLBME_ACCESS=full`. Change it in the configuration of your client and
restart the client. In Claude Code, remove the server first with `claude mcp remove --scope user gslbme` and add it again.

Tools above the level are not there at all, so no prompt can reach them. `GSLBME_ZONES=example.com` limits the server to some zones.

- Tools are marked as read-only or destructive, so that a client can ask you before it runs them. Leave that question on for changes.
- Changed and deleted records come back in the result with their old values, so that they can be put back.
- If someone else has unpublished changes in the same zone, the server saves but does not publish, because that would publish theirs too.
- Mistakes that GSLB.me accepts are refused with an explanation: a CNAME next to other records, an address as value of a CNAME, a
  hostname that is too long.
- Passwords in health checks and alerts are never shown to the assistant.

[Security](docs/security.md) has the details and what this does not protect against.

## Documentation

- [Clients](docs/clients.md): Cursor, VS Code, Docker, sharing a configuration, web versions
- [Configuration](docs/configuration.md): all environment variables
- [Tools](docs/tools.md): all tools and arguments
- [Security](docs/security.md): what the server does and does not protect
- [Server over HTTP](docs/remote.md): one server for a team
- [Troubleshooting](docs/troubleshooting.md): messages, limits of the API, and known surprises
- [Development](docs/development.md): how it is built and tested

## License

Apache License, Version 2.0 — see [LICENSE](/LICENSE)
