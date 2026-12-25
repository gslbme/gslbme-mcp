# Clients

The steps for Claude, Gemini, ChatGPT and Ollama are in the [README](../README.md#4-connect-it). This page has the rest.

The examples start the program on your machine. For a server that several people share, see [Server over HTTP](remote.md).

If the client says that it cannot find `gslbme-mcp`, use the full path of the program, such as `/home/you/go/bin/gslbme-mcp`. Desktop
applications often do not have the `PATH` of your shell.

## Share a configuration in a repository

Copy [`examples/mcp.json`](../examples/mcp.json) to `.mcp.json` for Claude Code. It takes the credentials from the environment of each
person, so no password is in the file. Gemini CLI reads the same block from `.gemini/settings.json`.

## Claude Desktop bundle

A release has a `.mcpb` file for each kind of computer, and `make package VERSION=v0.1.0` builds them in `dist/`. Open the file with Claude
Desktop: it asks for the username, the API password, the access level and the zones.

The program is not signed. If macOS or Windows refuses to run it, build it yourself and use the configuration in the README.

## Claude on the web

A custom connector in Claude needs a [server over HTTP](remote.md) that Anthropic can reach on the internet. The server signs clients in
with a fixed token, and Claude accepts that only where the dialog for a new connector shows **Request headers**, which is a beta for some
organizations. Enter there the header `Authorization` with the value `Bearer` and the token. Otherwise you need a proxy with OAuth in front.

## Gemini app

The Gemini app on the web can add custom apps by the URL of their MCP server (Settings, Connected Apps, Add a custom app). Google offers
this to personal accounts in the US at the time of writing, and describes only sign-in with OAuth. This server has no OAuth, so it needs a
proxy that offers it in front of the [server over HTTP](remote.md). Gemini CLI needs none of this.

## Cursor

The `mcpServers` block that the README shows for Claude Desktop, in `~/.cursor/mcp.json` or in `.cursor/mcp.json` of a project.

## VS Code

In `.vscode/mcp.json`. VS Code asks for the values once and stores them:

```json
{
  "inputs": [
    { "type": "promptString", "id": "gslbme-username", "description": "GSLB.me username" },
    { "type": "promptString", "id": "gslbme-password", "description": "GSLB.me API password", "password": true }
  ],
  "servers": {
    "gslbme": {
      "type": "stdio",
      "command": "gslbme-mcp",
      "env": {
        "GSLBME_USERNAME": "${input:gslbme-username}",
        "GSLBME_PASSWORD": "${input:gslbme-password}"
      }
    }
  }
}
```

## Docker

Build the image with `docker build -t gslbme-mcp .`, or use `ghcr.io/gslbme/gslbme-mcp` once it is published. Then use `docker` as the
command. `-i` is needed, and the variables without a value are taken from the environment of the client:

```json
{
  "mcpServers": {
    "gslbme": {
      "command": "docker",
      "args": ["run", "--rm", "-i", "-e", "GSLBME_USERNAME", "-e", "GSLBME_PASSWORD", "gslbme-mcp"],
      "env": { "GSLBME_USERNAME": "you@example.com", "GSLBME_PASSWORD": "..." }
    }
  }
}
```

## Other clients

The server speaks MCP over stdio, or streamable HTTP with `--http`. It offers tools only, no resources or prompts.
