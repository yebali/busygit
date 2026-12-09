<div align="center">

# busygit

**A terminal Git client for people juggling many branches at once.**

Every branch measured against its base, what still needs a push or a pull,
and the uncommitted work sitting in each worktree — on one screen.

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#requirements)
[![TUI](https://img.shields.io/badge/built%20with-Bubble%20Tea-ff69b4)](https://github.com/charmbracelet/bubbletea)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

<img src="assets/demo.gif" alt="busygit: staging files, a note next to the selected branch, the tags view, the commit graph, the command palette and tabs" width="100%">

</div>

## Why busygit

`git branch -vv` tells you a branch is "ahead 2", but not ahead of *what* it was cut from.
`git log --graph` shows history, but not which commits are still only on your machine.
And the half-finished change in your other worktree is invisible until you `cd` there.

busygit puts those answers side by side:

- **Branches against their base.** Each branch shows how far it is ahead of / behind the branch it came from (`develop +3`), and merged branches show the PR that merged them (`#41`).
- **Local vs. origin at a glance.** `↑2` to push, `↓1` to pull, `↑1 ↓2` when diverged, `∅` never pushed, `✗` deleted on the remote. The commit graph marks the very same commits with `↑`/`↓` next to their hashes. busygit fetches by itself every 5 minutes while its window is focused, quietly, so these stay current.
- **Uncommitted work in every worktree.** A `±5` column tells you which branches have changes lying around. Select one to browse them as a folder tree with a diff.

## Features

- 🌿 **Branch list with one ordering rule** — work in progress first, then branches with nothing of their own, then merged ones; most recent commit first within each group. Branches that exist only on origin sit in their own group, and `[` `]` turns the pane into a list of tags.
- 🪢 **Commit graph** across all branches, with smooth stems drawn as an image on terminals that support it (box-drawing characters elsewhere). Selecting a branch lights up its tip commit, also for a branch that exists only on origin.
- 📂 **Changes view** — uncommitted files of the selected branch's worktree, or the files of the selected commit, as a tree with a diff that shows old and new line numbers. Files are colored as in `git status` (green staged, red not staged); mark files (or all of them) to stage, unstage or discard them.
- **Branch and worktree activity.** A spinner marks the target row while an operation runs. The Branches pane footer names the operation and keeps its latest result, even after a deleted branch disappears. Fetch marks the origin group.
- ⚡ **Everyday operations** — check out (jumps into the branch's worktree if it has one), rebase, merge (merge commit, fast-forward, squash or cherry-pick), pull (fetches, then fast-forwards; when diverged it asks how: rebase, merge or reset to origin), push (asks before `--force-with-lease`), fetch, new branch, new worktree, change base, delete with a chosen scope.
- 🔑 **Several GitHub accounts** — when origin refuses fetch, pull, push or a remote branch delete, busygit tries the other accounts logged in to the GitHub CLI (`gh`), for its own commands only, and remembers the one that worked for that repository.
- 💬 **Feedback where you look** — notes and results show up as a small chip right next to the row they are about and never take a key; an error is a dialog you close with `enter` or `esc`, so a stray key can't act behind it.
- 🧭 **Command palette** (`ctrl+p`) with fuzzy search. Commands that can't run right now stay visible and tell you why.
- 🗂️ **Tabs** — one per project, reopened the next time you start; drag a tab to reorder.
- 🖱️ **Mouse support** — click rows and labels, drag pane borders to resize and tabs to reorder.
- ⌨️ **Input-method friendly** — on macOS the keyboard is switched to English while busygit runs and restored on exit; keys also work when a Korean source is active.

## Requirements

- macOS, Linux or Windows (Windows Terminal with PowerShell on Windows)
- Git on your PATH (Git for Windows on Windows)
- Go 1.27.4 or newer when building from source
- Bash, zsh or Windows PowerShell/PowerShell for the optional shell hook
- For the `y` clipboard shortcut on Linux, install `wl-clipboard` on Wayland or `xclip`/`xsel` on X11. Other commands work in a text-only terminal.
- For image stems: a terminal with kitty-graphics Unicode placeholders — detected automatically on iTerm2, kitty and Ghostty (tested on iTerm2 3.7)

## Install

On Windows and Linux, the release installation commands below require the first cross-platform release. To try the app before that release, build a checkout that includes Windows and Linux support.

After installing with Go, add the directory reported by `go env GOBIN` to your PATH. If `GOBIN` is empty, use the `bin` subdirectory of `go env GOPATH`.

### Windows

With Git for Windows and Go installed, open PowerShell in Windows Terminal and run:

```powershell
go install github.com/yebali/busygit@latest
```

To build and run the current checkout, run these commands from its root:

```powershell
go build -o busygit.exe .
.\busygit.exe
```

### Linux

With [Homebrew](https://brew.sh):

```sh
brew install yebali/tap/busygit
```

With Go:

```sh
go install github.com/yebali/busygit@latest
```

To build and run the current checkout, run these commands from its root:

```sh
go build -o busygit .
./busygit
```

### macOS

```sh
brew install yebali/tap/busygit
```

The [Go install and build commands](#linux) also work on macOS.

### Homebrew upgrades

On macOS and Linux, update an existing Homebrew installation with:

```sh
brew update
brew upgrade yebali/tap/busygit
```

`brew info yebali/tap/busygit` shows the stable version offered by the tap and the installed version. If Homebrew asks you to trust the formula, run `brew trust --formula yebali/tap/busygit`. Use `type -a busygit` if your shell still starts an older copy.

### Optional shell integration

The shell hook follows you into the worktree you switched to when you quit busygit. Make sure `busygit` is on your PATH.

For zsh, add this to `~/.zshrc`:

```sh
eval "$(busygit shell-init zsh)"
```

For Bash, add `eval "$(busygit shell-init bash)"` to `~/.bashrc`.

On Windows, add this to your PowerShell profile (`$PROFILE`):

```powershell
Invoke-Expression ((busygit.exe shell-init powershell) -join [Environment]::NewLine)
```

## Quick start

```sh
cd path/to/your/repo
busygit
```

The screen has five panes. Jump to any of them with its number, or walk through them with `←` `→`.

<img src="assets/screenshot.png" alt="busygit main screen with the Folder, Branches, Uncommitted, Commits and Diff panes" width="100%">

| Pane | What it shows |
|---|---|
| **1 Folder** | The project in this tab. `enter` opens another project in a new tab. |
| **2 Branches** | Every branch, its origin state, uncommitted file count and distance from its base; branches only on origin in their own group. `[` `]` switches to the tags, newest first. |
| **3 Uncommitted / Changes** | The selected branch's uncommitted files, or the selected commit's files. |
| **4 Commits** | The graph of all branches. Branch labels are clickable; `↑`/`↓` mark commits to push/pull. |
| **5 Diff** | The selected file. |

## Keys

| Key | Action |
|---|---|
| `↑` `↓` | Move |
| `←` `→` `tab`, `1`–`5` | Switch pane |
| `enter` | Show the selected branch's uncommitted changes / the selected commit's files |
| `space` | Check out (or jump to the branch's worktree) |
| `f` · `p` · `P` | Fetch now · Pull (fetches first; asks how when diverged) · Push |
| `r` · `m` | Rebase the current branch onto the selected one · Merge the selected branch into the current one |
| `b` · `w` · `B` | New branch · New worktree · Change base |
| `d` | Delete — choose how far (worktree, local branch, remote branch). On an `origin only` branch, confirm to delete it directly from origin |
| `y` | Copy the worktree path |
| `space` · `a` in Files | Mark a file · Mark all (or clear) |
| `s` · `u` · `d` in Files | Stage · Unstage · Discard (new files are deleted) the marked uncommitted files, or the one under the cursor |
| `/` | Search branches (or tags) |
| `[` `]` | Switch the Branches pane between branches and tags |
| `:` or `ctrl+p` | Command palette |
| `t` · `{` `}` · `x` | New tab · Previous / next tab · Close tab |
| `=` | Reset pane sizes |
| `?` | All keys and the legend |
| `q` | Quit |

The bottom line shows the keys of the focused pane. Press `?` any time for the full list and what every symbol means:

<img src="assets/keys.png" alt="busygit help overlay listing every key and the legend" width="100%">

## How it works

### Base branches

`main`, `release` and `develop` are treated as root branches. Every other branch has a **base** — the branch it was created from and will be merged back into.

- busygit records the base in `branch.<name>.gh-merge-base`, the same setting the GitHub CLI reads for `gh pr create`. Branches created with busygit (`b`, `w`) get it automatically; change it any time with `B`.
- Branches without a record get a best guess from the history and are labelled `guessed`.

Ahead/behind numbers in the right-hand column (`develop +3 ↓1`) are measured against that base, so a stacked branch is compared with the branch below it rather than with `develop`.

### Origin markers

| Marker | Meaning |
|---|---|
| *(nothing)* | Local and `origin/<name>` point at the same commit |
| `↑2` | 2 commits to push |
| `↓1` | 1 commit to pull |
| `↑1 ↓2` | Diverged — `p` asks how: rebase, merge or reset to origin |
| `∅` | No remote branch yet |
| `✗` | The remote branch was deleted |

In the commit graph, the same commits carry `↑` (blue) or `↓` (orange) before their hash, and `origin/<name>` marks where origin currently is.

### Configuration

| Variable | Effect |
|---|---|
| `BUSYGIT_STEMS=image` / `box` | Force image stems or box-drawing stems |

Tabs, recent projects, pane sizes and the GitHub account each origin was reached with (the login name only, never a token) are stored in `~/Library/Application Support/busygit/` on macOS, `$XDG_CONFIG_HOME/busygit/` (default `~/.config/busygit/`) on Linux, and `%AppData%\busygit\` on Windows.

## Development

### Homebrew releases

Push a stable `vMAJOR.MINOR.PATCH` tag on the commit to release. GitHub Actions tests the tagged source, verifies Homebrew installation and upgrade on Linux and macOS, creates the GitHub release, and pushes the tested formula and archive checksum to `yebali/homebrew-tap`. Store a fine-grained personal access token scoped to `yebali/homebrew-tap` with Contents read and write permission as the `HOMEBREW_TAP_PAT` Actions secret in `yebali/busygit`. Packaging PRs exercise the installation and upgrade against a preview of the next patch version.

### Tests

```sh
go vet ./...
go test -race ./...
```

Tests create throwaway Git repositories, so `git` must be on your `PATH`.

On macOS or Linux, run `go build -o busygit .` and `python3 tests/terminal_smoke.py ./busygit` to check the built app in a pseudo-terminal with color enabled and disabled.
On Windows, install the test dependency with `python -m pip install pywinpty==3.1.2`, build `busygit.exe`, and run `python tests/terminal_smoke.py .\busygit.exe`.

The native clipboard round-trip test writes to the desktop clipboard. CI runs it on disposable desktops. To opt in locally, set `BUSYGIT_TEST_DESKTOP_CLIPBOARD=1` and run `go test ./internal/ui -run '^TestDesktopClipboardRoundTrip$' -count=1`.

## License

[MIT](LICENSE)
