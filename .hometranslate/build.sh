#!/usr/bin/env bash
# Builds the preview: Homebox's real frontend plus a small overlay.
# HomeTranslate sets:
#   HT_SRC    a checkout of the repository
#   HT_OUT    where the finished static site goes (replaced only on success)
#   HT_WORK   a scratch folder that survives between builds
#   HT_TOOLS  HomeTranslate itself, for bridge/ and preview/
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
src=$HT_SRC out=$HT_OUT work=$HT_WORK
mkdir -p "$work/frontend" "$(dirname "$out")"

# Fresh sources, but keep node_modules so repeat builds are quick.
find "$work/frontend" -mindepth 1 -maxdepth 1 ! -name node_modules -exec rm -rf {} +
tar -C "$src/frontend" --exclude=./node_modules --exclude=./.nuxt --exclude=./.output --exclude=./dist -cf - . |
  tar -C "$work/frontend" -xf -
mv "$work/frontend/nuxt.config.ts" "$work/frontend/nuxt.config.homebox.ts"
cp -r "$here/overlay/." "$work/frontend/"
cp "$HT_TOOLS/bridge/bridge.js" "$work/frontend/lib/ht-bridge.js"
cp "$HT_TOOLS/bridge/bridge.d.ts" "$work/frontend/lib/ht-bridge.d.ts"

cd "$work/frontend"
export NUXT_TELEMETRY_DISABLED=1 CI=1
pnpm install --frozen-lockfile --prefer-offline
pnpm exec nuxt generate

next="$out.next"
rm -rf "$next"
cp -r .output/public "$next"
mkdir -p "$next/__ht"
cp "$here/fixtures.json" "$next/__ht/fixtures.json" 2>/dev/null || echo '{"ids":{},"responses":{}}' > "$next/__ht/fixtures.json"

# The frame script makes the app work inside a sandbox, wherever it is served from.
cp "$HT_TOOLS/bridge/frame.js" "$next/__ht/frame.js"
inject='<script src="__ht/frame.js"></script><script>window.__HOMEBOX_BASE__=new URL(document.baseURI).pathname</script>'
sed -i -e "s|<head>|<head>$inject|" -e 's|baseURL:"/"|baseURL:new URL(document.baseURI).pathname|' "$next/200.html"
grep -q '__ht/frame.js.*baseURL:new URL' <(tr -d '\n' < "$next/200.html")
mv "$next/200.html" "$next/index.html"

if [ -z "${HT_SKIP_INDEX:-}" ]; then
  node "$HT_TOOLS/preview/index.mjs" "$next" "$here/scenes.json"
fi

rm -rf "$out.old"
[ -e "$out" ] && mv "$out" "$out.old"
mv "$next" "$out"
rm -rf "$out.old"
