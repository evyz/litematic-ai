#!/usr/bin/env bash
# Copies every .env.example in the repo to .env next to it. An existing .env keeps its values and only gets the
# settings that are new in the example.
set -euo pipefail
cd "$(dirname "$0")/.."

find . \( -name node_modules -o -name .git \) -prune -o -name .env.example -print |
while IFS= read -r example; do
  target="${example%.example}"
  if [ -e "$target" ]; then
    added=
    while IFS= read -r line; do
      key="${line%%=*}"
      if [[ "$line" =~ ^[A-Z0-9_]+= ]] && ! grep -q "^$key=" "$target"; then
        [ -n "$added" ] || printf '\n# Added from %s\n' "$example" >> "$target"
        echo "$line" >> "$target"
        added="$added $key"
      fi
    done < "$example"
    echo "keep    $target${added:+, added$added}"
  else
    cp "$example" "$target"
    echo "create  $target"
  fi
done
