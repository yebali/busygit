#!/usr/bin/env bash
set -euo pipefail

stable='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
if [[ "$GITHUB_REF_TYPE" == tag ]]; then
  [[ "$GITHUB_REF_NAME" =~ $stable ]] || { echo "Expected a stable vMAJOR.MINOR.PATCH tag" >&2; exit 1; }
  version=${GITHUB_REF_NAME#v}
  source_ref="refs/tags/$GITHUB_REF_NAME"
else
  # Exercise an upgrade from the current stable release without publishing a tag.
  last=$(git tag --list 'v*' | grep -E "$stable" | sort -V | tail -n 1)
  version="${last%.*}.$((${last##*.}+1))"
  version=${version#v}
  source_ref=${PR_SHA:?missing pull request head}
fi
url="https://github.com/$SOURCE_REPO/archive/$source_ref.tar.gz"
curl --fail --silent --show-error --location --retry 3 "$url" -o "$RUNNER_TEMP/source.tar.gz"
sha=$(sha256sum < "$RUNNER_TEMP/source.tar.gz" | cut -d' ' -f1)
{
  echo "version=$version"
  echo 'formula<<END_FORMULA'
  sed -e "s|@SOURCE_URL@|$url|" -e "s/@VERSION@/$version/" -e "s/@SOURCE_SHA256@/$sha/" packaging/busygit.rb.in
  echo 'END_FORMULA'
} >> "$GITHUB_OUTPUT"
