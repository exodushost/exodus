#!/bin/sh
# Zips each skill for Claude Desktop (Customize → Skills → Upload expects the
# skill folder at the root of the archive). Output: build/skills/<name>.zip
set -eu
cd "$(dirname "$0")/.."
out="$PWD/build/skills"
rm -rf "$out"
mkdir -p "$out"
cd plugins/exodus/skills
for dir in */; do
  name="${dir%/}"
  zip -qrX "$out/$name.zip" "$name"
done
ls "$out"
