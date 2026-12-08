#!/usr/bin/env bash
set -euo pipefail

if [[ "$RUNNER_OS" == Linux ]]; then
  eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"
fi
package=yebali/tap/busygit
brew tap yebali/tap
brew trust --formula "$package"
formula="$(brew --repo yebali/tap)/Formula/busygit.rb"
candidate="$RUNNER_TEMP/busygit.rb"
printf '%s\n' "$FORMULA" > "$candidate"
# v0.0.6 was macOS-only. On the first Linux release, or when replaying a
# published version, exercise the upgrade with the candidate source at 0.0.0.
installed_version=$(brew info --json=v2 "$package" | jq -r '.formulae[0].versions.stable')
if { [[ "$RUNNER_OS" == Linux ]] && grep -q 'depends_on :macos' "$formula"; } ||
   ! ruby -rrubygems -e 'exit(Gem::Version.new(ARGV[0]) < Gem::Version.new(ARGV[1]))' "$installed_version" "$VERSION"; then
  sed 's/^  version ".*"/  version "0.0.0"/' "$candidate" > "$formula"
fi
brew install "$package"
cp "$candidate" "$formula"
brew upgrade "$package"
test "$(basename "$(realpath "$(brew --prefix "$package")")")" = "$VERSION"
HOMEBREW_DEVELOPER=1 brew test "$package"
