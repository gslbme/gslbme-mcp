# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/), the versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

- Builds with Go 1.27.0 and later; it needed 1.27.5.
- The assistant can explain why a tool is missing, such as `delete_geohost` below the access level `full`.
- README: how to build from local files, and how to connect Claude, Gemini, ChatGPT and Ollama.

## [0.1.0]

First version.

- 25 tools for zones, records, geohosts, targets, statistics and graphs, on the GSLB.me REST API v3.0.
- Access levels `read`, `write` and `full`, and a limit to some zones.
- MCP over stdio, and over HTTP with a token.
- `check` command, container image, and bundles for Claude Desktop.
- Mock API to try it without an account.
