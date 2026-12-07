#!/bin/sh
# Prepares site/ for GitHub Pages (used by .github/workflows/pages.yml).
#   BASE_URL=https://me.github.io/ocluso BASE_PATH=/ocluso site/pages.sh OUT_DIR
set -eu
: "${BASE_URL:?set BASE_URL to the public address}"
BASE_PATH=${BASE_PATH:-}
out=${1:?usage: site/pages.sh OUT_DIR}
src=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$out"
cp "$src"/*.html "$src"/*.css "$src"/*.js "$src"/*.svg "$src"/*.png "$src"/*.webp "$src"/robots.txt "$src"/sitemap.xml "$src"/llms.txt "$out"/
v=$(cat "$out"/*.css "$out"/*.js "$out"/*.svg | cksum | cut -d' ' -f1)
for f in "$out"/*.html "$out"/robots.txt "$out"/sitemap.xml "$out"/llms.txt; do
  sed -e "s#https://ocluso\\.example\\.com#${BASE_URL%/}#g" -e "s#?v=dev#?v=$v#g" "$f" > "$f.tmp"
  mv "$f.tmp" "$f"
done
# 404.html uses root-relative links so it works at any depth; a project site lives under a path.
sed -e "s#href=\"/#href=\"${BASE_PATH%/}/#g" "$out/404.html" > "$out/404.tmp"
mv "$out/404.tmp" "$out/404.html"
