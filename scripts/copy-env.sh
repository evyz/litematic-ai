#!/usr/bin/env bash
# Copies every .env.example in the repo to .env next to it. Existing .env files are kept.
set -euo pipefail
cd "$(dirname "$0")/.."

find . \( -name node_modules -o -name .git \) -prune -o -name .env.example -print |
while IFS= read -r example; do
  target="${example%.example}"
  if [ -e "$target" ]; then
    echo "keep    $target"
  else
    cp "$example" "$target"
    echo "create  $target"
  fi
done
