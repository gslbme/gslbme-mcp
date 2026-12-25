#!/usr/bin/env bash
# Checks the description for the MCP Registry, server.json, for a version, and
# publishes it. The version and the image tag in the file are set from the tag.
# Usage: scripts/registry.sh v1.2.3            only check, changes nothing
#        scripts/registry.sh v1.2.3 publish    in GitHub Actions, for the login
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?usage: scripts/registry.sh v1.2.3 [publish]}

# To upgrade, take the new checksum from the release of the registry.
publisher=v1.8.28
sum=8ba42ca239ce11eea875c006dd258e7992ee0bbac2ebc8adcb3a5aeeb9493943
archive=mcp-publisher_linux_amd64.tar.gz

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL --retry 3 -o "$work/$archive" \
  "https://github.com/modelcontextprotocol/registry/releases/download/$publisher/$archive"
echo "$sum  $work/$archive" | sha256sum -c --quiet
tar -xzf "$work/$archive" -C "$work" mcp-publisher

jq --arg tag "$tag" '.version = ($tag | ltrimstr("v"))
  | .packages[].identifier |= sub(":[^:/]*$"; ":" + $tag)' server.json > "$work/server.json"
name=$(jq -r .name "$work/server.json")
# The name before 0.1.1. The registry does not allow a server under two names.
former=io.github.gslbme/gslbme-mcp
image=$(jq -r '.packages[0].identifier' "$work/server.json")
# The registry accepts the image only if it has this label.
if ! grep -qF "LABEL io.modelcontextprotocol.server.name=\"$name\"" Dockerfile; then
  echo "error: the label in Dockerfile does not have the name in server.json, $name" >&2
  exit 1
fi
"$work/mcp-publisher" validate "$work/server.json"
[ "${2:-}" = publish ] || exit 0

# The registry reads the image without a login. A new package is private.
path=${image#ghcr.io/}
path=${path%:*}
token=$(curl -sS --retry 3 "https://ghcr.io/token?scope=repository:$path:pull" | jq -r '.token // empty')
status=$(curl -sS --retry 3 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $token" \
  -H 'Accept: application/vnd.oci.image.index.v1+json' "https://ghcr.io/v2/$path/manifests/$tag")
if [ "$status" != 200 ]; then
  settings="https://github.com/orgs/${path%%/*}/packages/container/${path#*/}/settings"
  echo "::error::$image cannot be read without a login (HTTP $status). Make the package public at $settings, then choose 'Re-run failed jobs' here."
  exit 1
fi

"$work/mcp-publisher" login github-oidc
# An identical version that is already there is no error, so a job can run again.
"$work/mcp-publisher" publish --skip-existing "$work/server.json"
echo "$name ${tag#v} is in the MCP Registry"

# This list has no withdrawn versions, so it is empty after the first time.
listed=$(curl -sS --retry 3 "https://registry.modelcontextprotocol.io/v0.1/servers/${former/\//%2F}/versions" | jq '.servers // [] | length')
if [ "$listed" != 0 ]; then
  "$work/mcp-publisher" status --status deleted --all-versions --yes --message "Renamed to $name" "$former"
fi
