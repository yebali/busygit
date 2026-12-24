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

`git branch -vv` tells you a branch is "behind 2", but not behind *what* it was cut from.
`git log --graph` shows history, but not which commits are still only on your machine.
And the half-finished change in your other worktree is invisible until you `cd` there.

busygit puts those answers side by side:

- **Branches against their base.** A branch that has fallen behind the branch it came from shows by how much (`develop ↓3`), so you can tell which ones need a rebase.
- **Local changes in another terminal.** The active tab watches the Git metadata and worktree root, even while another pane has focus. A check every 3 seconds catches missed events and edits in nested folders.
- **Local vs. origin at a glance.** `↑2` to push, `↓1` to pull, `↑1 ↓2` when diverged, `∅` never pushed, `✗` deleted on the remote. The commit graph marks the very same commits with `↑`/`↓` next to their hashes. busygit fetches by itself every 5 minutes while its window is focused and idle, without a dialog, so these stay current; the top bar shows when origin was last fetched.
- **Uncommitted work in every worktree.** A `±5` column tells you which branches have changes lying around. Select one to browse them as a folder tree with a diff.

## Features

- 🌿 **Branch list with one ordering rule** — work in progress first, then branches with nothing of their own, such as merged ones; most recent commit first within each group. Branches that exist only on origin sit in their own group, and `[` `]` turns the pane into a list of tags.
- 🪢 **Commit graph** across all branches, with smooth stems drawn as an image on terminals that support it, such as iTerm2 (box-drawing characters elsewhere; see [Recommended terminal](#recommended-terminal)). Selecting a branch or a tag lights up its commit, also for a branch that exists only on origin.
- 📂 **Changes view** — the Files pane keeps the uncommitted files of the folder you are in; the Diff pane shows the files of the selected commit (or another worktree's uncommitted files) as a tree on the left and the diff, with old and new line numbers, on the right. For the uncommitted files the Files pane already lists, the Diff pane shows only the diff. Folders fold with `enter`. Files are colored as in `git status` (green staged, red not staged); mark files (or all of them) to stage, unstage or discard them.
- **Branch and worktree activity.** A spinner marks the target row while an operation runs. The Branches pane footer names the operation and keeps its latest result, even after a deleted branch disappears. Fetch marks the origin group.
- ⚡ **Everyday operations** — check out (jumps into the branch's worktree if it has one), rebase, merge (merge commit, fast-forward, squash or cherry-pick), pull (fetches, then fast-forwards; when diverged it asks how: rebase, merge or reset to origin), push (asks before `--force-with-lease`), fetch, new branch, new worktree, change base, delete with a chosen scope.
- 🔑 **Several GitHub accounts** — when an HTTPS origin refuses fetch (also the automatic one), pull, push or a remote branch delete, busygit tries the other accounts logged in to the GitHub CLI (`gh`), for its own commands only, and remembers the one that worked for that origin URL. SSH origins are used as they are.
- 💬 **Feedback where you look** — notes and results show up as a small chip right next to the row they are about and never take a key; an error is a dialog you close with `enter` or `esc`, so a stray key can't act behind it.
- 🧭 **Command palette** (`ctrl+p`) with fuzzy search, which also matches Korean names such as 체크아웃 or 펫. Commands that can't run right now stay visible and tell you why.
- 🗂️ **Tabs** — one per project, reopened the next time you start; drag a tab to reorder.
- 🖱️ **Mouse support** — click rows and labels, drag pane borders to resize and tabs to reorder.
- **Window pets** are off by default. Press `:`, search for `pet`, and open **My pet** to enable Cat or an installed pet pack. It walks along the bottoms of panes 2–5 and, after 20–45 seconds of walking in one, flies on to the next visible pane. Drag it into a pane and release it above the floor to watch it fall. You can catch it midair or let it land. The same menu lets you import a pet pack from a folder, change its name, preview its movements, or pause roaming.
- ⌨️ **Vim keys** (off by default; turn on from `:`) — `hjkl`, `gg`/`G`, page moves, counts like `5j`, `ctrl+w` pane jumps, `dd`/`yy`, and `V` to mark a range of files. See [Vim keys](#vim-keys).
- ⌨️ **Input-method friendly** — on macOS the keyboard is switched to English while busygit's window is focused and restored when it loses focus or busygit exits; keys also work when a Korean source is active.

## Requirements

- macOS, Linux or Windows (Windows Terminal with PowerShell on Windows)
- Git on your PATH (Git for Windows on Windows)
- Go 1.27.4 or newer when building from source
- Bash, zsh or Windows PowerShell/PowerShell for the optional shell hook
- To copy branch names, commit IDs or worktree paths on Linux, install `wl-clipboard` on Wayland or `xclip`/`xsel` on X11. Other commands work in a text-only terminal.
- For the smooth commit graph: a terminal with kitty-graphics Unicode placeholders. See [Recommended terminal](#recommended-terminal).

## Recommended terminal

**On macOS, use [iTerm2](https://iterm2.com).** busygit draws the commit graph's stems as an image with smooth curves, and only terminals that show kitty-graphics Unicode placeholders can display it. Everywhere else the graph falls back to box-drawing characters (`│ ─ ╭ ╯`), which look stiff and, with some fonts or line spacing, show square corners and gaps between rows.

| Terminal | Commit graph |
|---|---|
| iTerm2 (tested on 3.7) | Image |
| Ghostty, kitty | Image |
| macOS Terminal | Box-drawing characters — it has no image support |
| Windows Terminal, conhost, WezTerm | Box-drawing characters — no Windows terminal supports kitty-graphics placeholders yet |
| Any terminal inside tmux | Box-drawing characters unless `BUSYGIT_STEMS=image` is set |

busygit recognizes iTerm2, Ghostty and kitty from `TERM_PROGRAM`, `TERM` and `KITTY_WINDOW_ID`, then asks the terminal whether it accepts an image, and uses box-drawing characters if it refuses. `BUSYGIT_STEMS` overrides the choice; see [Configuration](#configuration).

If you stay with box-drawing characters, set the terminal's line spacing to 1 and use a font that has rounded box-drawing corners, such as SF Mono, Menlo or Cascadia Code. In Windows Terminal, keep `font.builtinGlyphs` on so the terminal draws the lines itself.

## Install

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

The built-in hooks create a temporary file before launching busygit and remove it afterward. Custom hooks must also create a regular file first and pass its path in `BUSYGIT_CD_FILE`. When writing the worktree path, busygit rejects missing files and symbolic links.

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

The screen has up to five panes. Jump to any of them with its number, or walk through them with `←` `→`. Pane 5 appears only when there are files to show; on a short window the Folder pane is hidden, and under 80 columns the panes stack.

<img src="assets/screenshot.png" alt="busygit main screen with the Folder, Branches, Uncommitted, Commits and Diff panes" width="100%">

| Pane | What it shows |
|---|---|
| **1 Folder** | The project in this tab. `enter` opens another project in a new tab. |
| **2 Branches** | Every branch, its origin state, uncommitted file count and distance from its base; branches only on origin in their own group. `[` `]` switches to the tags, newest first. |
| **3 Uncommitted** (Files in the key help) | The uncommitted files of this folder (the ✓ branch), as a folder tree. `enter` on a folder folds it (`▸`, with its file count) or opens it. |
| **4 Commits** | The graph of all branches. Branch labels are clickable; `↑`/`↓` mark commits to push/pull. |
| **5 Changes** (Diff in the key help) | On the left, the files of the selected commit, of another worktree's uncommitted changes, or (coming from 3) the same tree as 3; on the right, the diff of the file under that tree's cursor. |

## Keys

| Key | Action |
|---|---|
| `↑` `↓` | Move |
| `←` `→` `tab`, `1`–`5` | Switch pane |
| `enter` | Show the selected branch's uncommitted changes (the ✓ branch's in 3, another worktree's in 5), or move to Commits when it has none / the selected commit's files in 5 / on the `origin only` group title, fold or open the group |
| `space` | Check out (or jump to the branch's worktree). On a branch only on origin (`○`), choose here or a new worktree |
| `f` · `p` · `P` | Fetch now · Pull (fetches first; asks how when diverged) · Push |
| `r` · `m` | Rebase the current branch onto the selected one · Merge the selected branch into the current one |
| `b` · `w` · `B` | New branch · New worktree · Change base |
| `d` | Delete — choose how far (worktree, local branch, remote branch). On an `origin only` branch, confirm to delete it directly from origin. The result shows the deleted branch's last commit; **Restore deleted branch** in the palette brings a local branch back with its base, description and upstream, and moves its child branches back under it, while the tab stays open. Worktrees and remote branches are not restored |
| `y` | Copy the worktree path |
| `c` | In Branches (2), copy the selected branch's name (without `origin/`) or, in the tags view, the tag's name. In Commits (4), copy the selected commit's full ID; the uncommitted changes row has none. You can also use `⌘C`, `Ctrl+C` or `Ctrl+Shift+C` if your terminal forwards the shortcut. |
| `enter` on a file tree | Show the diff · on a folder, fold or open it (folds stay while you move between commits) |
| `space` · `a` on uncommitted files | Mark a file (on a folder, its files) · Mark all (or clear) |
| `s` · `u` · `d` on uncommitted files | Stage · Unstage · Discard (new files are deleted) the marked files, or the file or folder under the cursor |
| `/` | Search changed file paths in Files (3) or Changes (5), including folded folders. Press `/` right after selecting a commit in Commits (4) to search its files in 5. Use `↑` `↓` to preview, `enter` to select or `esc` to return. Elsewhere, search branches or tags |
| `[` `]` | Switch the Branches pane between branches and tags. Branch operations are off in the tags view |
| `:` or `ctrl+p` | Command palette |
| `t` · `{` `}` · `x` | New tab · Previous / next tab · Close tab |
| `=` | Reset pane sizes |
| `?` | All keys and the legend |
| `esc` | Cancel · back |
| `q` | Quit from any pane. If an operation is running, press `Ctrl+C` after `q` to quit immediately. |
| `Ctrl+C` outside Branches (2) and Commits (4) | Quit. Press again to quit immediately while an operation is running. |

The bottom line shows the keys of the focused pane. Press `?` any time for the full list and what every symbol means:

<img src="assets/keys.png" alt="busygit help overlay listing every key and the legend" width="100%">

### Vim keys

Turn them on from the command palette: press `:` and pick **Vim keys: turn on**. The setting is remembered; pick it again to turn it off. While it is on, the right end of the bottom line shows `VIM`, the keys of a sequence you are typing (`5d`), or `-- RANGE --` while you mark a range. Arrow keys and every key not listed below work as before.

| Key | Action |
|---|---|
| `h` `j` `k` `l` | Left · down · up · right |
| `gg` · `G` | Top · bottom of the pane |
| `ctrl+d` `ctrl+u` · `ctrl+f` `ctrl+b` | Half page · full page down / up (inside tmux, `ctrl+b` goes to tmux) |
| `5j`, `3ctrl+d` | A count repeats a move. Digits are counts, so `1`–`5` no longer jump to panes |
| `ctrl+w` then `h` `j` `k` `l` · `w` | Jump to the pane in that direction · next pane |
| `n` · `N` | Next · previous hit of the last `/` search (the file trees in 3 and 5 keep separate searches per tab) |
| `dd` · `yy` | Delete (in Files: discard) · Copy the worktree path. A single `d` or `y` waits for the second key |
| `V` in a file list | In Files or the Diff pane's file tree, mark a range with `j` `k` (a folder row marks its files); it adds to the files marked with `space`, and `s` `u` `dd` act on all of them. Uncommitted changes only. `V` again or `esc` stops |
| `za` | On the `origin only` group title, fold or open the group |
| `ctrl+n` `ctrl+p` | Move in lists you can type into (commands, help, new tab); letters there still type |

`{` `}` still switch tabs. A key that doesn't finish a sequence cancels it.

## How it works

### Base branches

`main`, `release` and `develop` are treated as root branches. Every other branch has a **base** — the branch it was created from and will be merged back into.

- busygit records the base in `branch.<name>.gh-merge-base`, the same setting the GitHub CLI reads for `gh pr create`, and writes `PR: <base>` to `branch.<name>.description`. Branches created with busygit (`b`, `w`) get it automatically; change it any time with `B`. A rebase that moves a branch onto another base, and a delete that moves child branches onto the deleted branch's base, update it too.
- Branches without a record, or whose recorded base no longer exists, get a best guess: the root branch the fewest commits away, ties broken by prefix (`hotfix/` → `main`, `bugfix/` → `release`, `feature/` → `develop`), then `develop`. `B` shows whether the current base is saved or guessed.

The right-hand column shows how many commits a branch is behind that base (`develop ↓1`) and stays empty when it is not behind. It is measured against `origin/<root>` when the base is a root branch with an origin copy, so a stacked branch is compared with the branch below it rather than with `develop`. A branch whose commits are all in its base, such as a merged one, has nothing of its own and sorts below the branches in progress.

### Branch labels

| Label | Meaning |
|---|---|
| `✓` | The branch checked out in this folder |
| `[W]` | Checked out in another worktree |
| `rebasing` | A rebase is in progress in its worktree |
| `○` | Exists only on origin, listed in the `origin only · N` group |
| `±5` | 5 uncommitted files in its worktree |

### Origin markers

| Marker | Meaning |
|---|---|
| *(nothing)* | Local and `origin/<name>` point at the same commit |
| `↑2` | 2 commits to push |
| `↓1` | 1 commit to pull |
| `↑1 ↓2` | Diverged — `p` asks how: rebase, merge or reset to origin |
| `∅` | No remote branch yet |
| `✗` | The remote branch was deleted |

The markers are hidden while a fetch runs.

In the commit graph, the same commits carry `↑` (blue) or `↓` (orange) before their hash, and `origin/<name>` marks where origin currently is.

### Configuration

| Variable | Effect |
|---|---|
| `BUSYGIT_STEMS=image` / `box` | Force image stems (skips the terminal check, works inside tmux) or box-drawing stems. Unset, busygit decides as [Recommended terminal](#recommended-terminal) describes |

Tabs, recent projects, pane sizes, the Vim keys setting, pet preferences and the GitHub account each origin was reached with (the login name only, never a token) are stored in `~/Library/Application Support/busygit/` on macOS, `$XDG_CONFIG_HOME/busygit/` (default `~/.config/busygit/`) on Linux, and `%AppData%\busygit\` on Windows.

On macOS and Linux, busygit creates configuration and pet pack directories with mode `0700` and files with mode `0600`. Existing directories keep their permissions.

### Pet packs

Cat ships with busygit. To add another companion, open **My pet** and drag its folder onto the terminal window, or select **Import**, type the folder's path (Tab completes folder names) and press Enter. Dropping works on any row in terminals that paste a dropped file's path. A folder of packs, such as another `pets` folder, imports every pack in it. busygit copies `pet.json` and the PNG strips it names into `pets/<id>` inside the busygit configuration directory above, so the original folder can be moved or deleted. The imported companion is selected, so press Enter to save it.

Importing a pack whose ID is already installed replaces it. A pack that fails the checks below is skipped with the reason, and an installed pack with its ID stays as it was. If installation fails during replacement, busygit tries to restore the previous pack. If restoration also fails, the error dialog shows the saved folder under `pets/.replaced-*/<id>`. Import that folder to recover the pack.

You can also copy a pack folder into `pets/` yourself and reopen **My pet**. Remove a pack's folder from `pets/` and reopen **My pet** to uninstall it. If a saved pack is missing, busygit shows Cat and remembers the selection for when the pack returns.

A pet pack needs a v2 `pet.json`, four base animations (`walk` on a pane's floor, `run` while falling after a drop, `fly` while dragged or flying to another pane, `land`; packs that still name `fly` `carry` keep working), and at least three custom animation IDs. Incomplete packs are skipped with a message in **My pet** and the HTML gallery. To upgrade a v1 sheet, export each action as its own strip and add a v2 manifest. In **My pet**, highlight **Preview** and use ←/→ to cycle through the four base animations and every custom action, including when auto-roam is off.

```json
{
  "schemaVersion": 2,
  "id": "cloud-fox",
  "name": "Cloud Fox",
  "animations": {
    "walk": { "file": "walk.png", "fps": 8 },
    "run": { "file": "run.png", "fps": 12 },
    "fly": { "file": "fly.png", "fps": 8 },
    "land": { "file": "land.png", "fps": 16 },
    "shake-tail": { "file": "shake-tail.png", "fps": 10, "label": "Tail wag" },
    "snack": { "file": "snack.png", "fps": 12 },
    "sniff": { "file": "sniff.png", "fps": 8 }
  },
  "behaviors": [
    { "on": "roaming", "everySeconds": [12, 25], "play": "shake-tail" },
    { "on": "pane-enter", "play": "snack" },
    { "on": "land", "play": "sniff" }
  ]
}
```

To double a pet's width and height, add `"displayScale": 2` next to `"name"` at the top level of its `pet.json`. Omitting this field or setting it to `1` keeps the usual 12 × 6 terminal cells. A value of `2` uses up to 24 × 12 cells and enlarges the **My pet** preview. The original PNGs and frame timing stay the same.

Enlarged pets roam in panes with the most room for them. If only one pane fits, the pet flies across it. You can still drag the pet into a smaller pane, where it shrinks to fit.

Each PNG is a horizontal strip of square frames in playback order. Frames are 96×96 pixels, or 192, 288 or 384 pixels square for detailed artwork that should stay sharp on high-density displays. Every strip in a pack uses the same size. A six-frame walk at 96 pixels is 576×96. The animation length is the total frame count divided by `fps`. Positive fractional rates such as `0.5` hold a frame for two seconds. Playback supports up to 60 FPS.

There is no pack-format limit on the total frames or total playtime of an action. For long sequences, replace `file` with an ordered `files` list, for example `"concert": {"files": ["intro.png", "verse.png", "outro.png"], "fps": 16}`. Strips can have different lengths and playback crosses their boundaries without resetting. The terminal decodes the current strip on demand. Keep each PNG within 8 MiB on disk and the 64 MiB decode budget (width × height × 8 bytes), and `pet.json` within 1 MiB. Add another strip when needed.

BusyGit mirrors right-facing artwork per frame. For asymmetric art, use `leftFile` with `file`, or `leftFiles` with `files`. Each left strip must match the frame count of its right counterpart.

The four reserved animations play while walking (`walk`), falling after a drop (`run`), being dragged or flying to another pane (`fly`), and touching down after release (`land`). Landing plays once, even with auto-roam paused. Choose a separate ID for each custom action. An animation without a behavior is available in Preview. Set its optional `label` to choose the name shown in My pet and the HTML preview.

| Behavior event | When it plays |
|---|---|
| `roaming` | After a random amount of walking time. All `roaming` rules share one countdown: its length comes from a random rule's `everySeconds` range, divided by the number of `roaming` rules, and it carries across pane crossings. Each time, one of the animations any rule plays is picked, each as likely as the others. |
| `pane-enter` | When the pet completes an automatic crossing into another pane. Any `pane-enter` rule turns this on; the animation is then picked at random, each one any rule plays as likely as the others. |
| `land` | After the base landing animation finishes, with auto-roam on. |

A behavior normally plays to the last frame and resumes roaming. Set `"loop": true` on an individual behavior to repeat indefinitely until interrupted, for example `{"on":"land","play":"concert","loop":true}`. Grabbing the pet or opening **My pet** ends that action. With `"movement": "stop"` (the default) the pet stays in place. With `"movement": "continue"` it walks along the current pane during playback. Pausing auto-roam disables automatic behaviors. For several rules on the same landing, BusyGit chooses one; after a pane entry it picks among all the pack's behavior animations, as `pane-enter` above describes.

Pack IDs must match the folder name. Pack and animation IDs use up to 64 lowercase ASCII letters, digits, or hyphens and start with a letter or digit. The pack ID `cat` is reserved. Display names accept up to 32 printable characters. The bundled [Cat](internal/ui/petart/cat/pet.json) manifest is a working example.

To see all base and custom actions side by side, open the [offline HTML gallery](docs/pet-actions.html) in a browser and choose a pack folder or its parent `pets` folder. Reopen a folder after editing it to refresh its animations.

For the gallery, an animation may include a `label` and a `reference` object. Set `reference.video` to the 11-character YouTube video ID and `reference.start` to the start time in whole seconds. An optional `reference.label` can identify the episode and timestamp. The gallery plays the local PNGs offline and opens the reference when you click its link.

## Development

### Homebrew releases

Push a stable `vMAJOR.MINOR.PATCH` tag on the commit to release. GitHub Actions tests the tagged source, verifies Homebrew installation and upgrade on Linux and macOS, creates the GitHub release, and pushes the tested formula and archive checksum to `yebali/homebrew-tap`. Store a fine-grained personal access token scoped to `yebali/homebrew-tap` with Contents read and write permission as the `HOMEBREW_TAP_PAT` Actions secret in `yebali/busygit`. Packaging PRs exercise the installation and upgrade against a preview of the next patch version.

### Tests

```sh
go vet ./...
go test -race ./...
```

Tests create throwaway Git repositories, so `git` must be on your `PATH`. CI runs the Windows tests without `-race`.

On macOS or Linux, run `go build -o busygit .` and `python3 tests/terminal_smoke.py ./busygit` to check the built app in a pseudo-terminal with color enabled and disabled.
On Windows, install the test dependency with `python -m pip install pywinpty==3.1.2`, build `busygit.exe`, and run `python tests/terminal_smoke.py .\busygit.exe`.

The clipboard tests **overwrite the desktop clipboard**. CI runs them on disposable desktops. To opt in locally, set `BUSYGIT_TEST_DESKTOP_CLIPBOARD=1` and run either of these tests.

- `go test ./internal/ui -run '^TestDesktopClipboard' -count=1` checks the native clipboard with a worktree path and, on Windows, that copying keeps the console's code page.
- `python3 -B tests/commit_copy_e2e.py ./busygit` (Windows uses `python -B tests/commit_copy_e2e.py .\busygit.exe`) selects commits in pane 4, compares the clipboard with Git's full IDs and checks that copying the uncommitted row leaves it unchanged. It also copies a branch name in pane 2. Unix tests also send mouse clicks and the terminal sequences for `⌘C` and `Ctrl+Shift+C`.

On Linux with `xvfb`, `xauth` and `xclip` installed, run the end-to-end test on an isolated X11 desktop with this command.

```sh
xvfb-run -a env -u WAYLAND_DISPLAY XDG_SESSION_TYPE=x11 BUSYGIT_TEST_DESKTOP_CLIPBOARD=1 python3 -B tests/commit_copy_e2e.py ./busygit
```

## License

The busygit code is licensed under [MIT](LICENSE). The character artwork in `internal/ui/petart/` is separate from the code license.
