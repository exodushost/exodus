#!/bin/sh
# Packs Claude Desktop bundles (.mcpb) from the binaries goreleaser built:
#   sh scripts/mcpb.sh v0.1.0   →   build/mcpb/exodus-<os>-<arch>.mcpb
# Needs jq and npx; run after `goreleaser release` (or `build`).
set -eu
cd "$(dirname "$0")/.."
version="${1#v}"
out="$PWD/build/mcpb"
rm -rf "$out"
mkdir -p "$out"

for target in darwin/arm64 darwin/amd64 windows/amd64; do
  os="${target%/*}"
  arch="${target#*/}"
  bin="$(jq -r --arg os "$os" --arg arch "$arch" \
    '.[] | select(.type == "Binary" and .goos == $os and .goarch == $arch) | .path' \
    dist/artifacts.json | head -n 1)"
  [ -n "$bin" ] || { echo "no $os/$arch binary in dist" >&2; exit 1; }
  platform="$os"
  exe=exodus
  if [ "$os" = windows ]; then
    platform=win32
    exe=exodus.exe
  fi

  dir="$out/$os-$arch"
  mkdir -p "$dir/server"
  cp "$bin" "$dir/server/$exe"
  chmod 0755 "$dir/server/$exe"
  cp plugins/exodus/.claude-plugin/icon.png "$dir/icon.png"
  jq -n --arg version "$version" --arg exe "$exe" --arg platform "$platform" '{
    manifest_version: "0.3",
    name: "exodus",
    display_name: "exodus.host",
    version: $version,
    description: "Create exodus.host servers, run commands over SSH, upload files and deploy projects.",
    long_description: "Manage exodus.host VPS servers from Claude: create and resize servers, run commands and upload files over SSH, manage firewalls, VPCs and snapshots. Sign in with the login tool: it opens exodus.host in the browser for approval.",
    author: { name: "exodus.host", email: "support@exodus.host", url: "https://exodus.host" },
    homepage: "https://exodus.host",
    documentation: "https://github.com/exodushost/exodus#readme",
    support: "https://github.com/exodushost/exodus/issues",
    repository: { type: "git", url: "https://github.com/exodushost/exodus" },
    license: "MPL-2.0",
    keywords: ["vps", "hosting", "ssh", "deploy", "servers"],
    icon: "icon.png",
    server: {
      type: "binary",
      entry_point: ("server/" + $exe),
      mcp_config: { command: "${__dirname}/server/exodus", args: ["mcp"], env: {} }
    },
    compatibility: { platforms: [$platform] }
  }' > "$dir/manifest.json"
  npx -y @anthropic-ai/mcpb pack "$dir" "$out/exodus-$os-$arch.mcpb"
  rm -rf "$dir"
done
ls -l "$out"
