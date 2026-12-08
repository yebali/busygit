#!/usr/bin/env bash
set -euo pipefail

candidate="$RUNNER_TEMP/busygit.rb"
printf '%s\n' "$FORMULA" > "$candidate"
formula=Formula/busygit.rb
cd tap
git config user.name 'github-actions[bot]'
git config user.email '41898282+github-actions[bot]@users.noreply.github.com'
for attempt in 1 2 3; do
  git fetch origin refs/heads/main
  git checkout --detach FETCH_HEAD
  current=$(sed -nE 's|^  url ".*/v([0-9]+\.[0-9]+\.[0-9]+)\.tar\.gz"$|\1|p' "$formula")
  : "${current:?could not determine the published formula version}"
  if [[ "$(printf '%s\n' "$current" "$VERSION" | sort -V | tail -n 1)" != "$VERSION" ]]; then
    echo "The tap already offers $current. Keeping the newer version."
    exit 0
  fi
  if ! gh release view "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" >/dev/null; then
    gh release create "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" --verify-tag --generate-notes
  fi
  if cmp -s "$candidate" "$formula"; then exit 0; fi
  cp "$candidate" "$formula"
  git add -- "$formula"
  git commit -m "busygit $VERSION"
  if git push origin HEAD:refs/heads/main; then exit 0; fi
done
exit 1
