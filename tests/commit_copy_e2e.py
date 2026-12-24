"""Drive panes 2 and 4 in the built app and check the desktop clipboard byte for byte."""

import os
from pathlib import Path
import subprocess
import sys
import tempfile

from terminal_smoke import read_until, terminal, terminal_environment


def clipboard():
    if sys.platform == "darwin":
        command = ["pbpaste"]
    elif os.name == "nt":
        command = ["powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command",
                   "$ErrorActionPreference='Stop'; [Console]::Write((Get-Clipboard -Raw))"]
    elif os.getenv("WAYLAND_DISPLAY") or os.getenv("XDG_SESSION_TYPE") == "wayland":
        command = ["wl-paste", "--no-newline"]
    else:
        command = ["xclip", "-selection", "clipboard", "-out"]
    return subprocess.check_output(command, timeout=10)


def click(row):
    # SGR mouse coordinates start at 1. Column 120 is inside the 160-column
    # terminal's commit pane, away from branch labels and the panel borders.
    return f"\x1b[<0;120;{row}M\x1b[<0;120;{row}m"


def check_copy(stream, send, commits):
    read_until(stream, b"Branches")
    send("4")
    read_until(stream, b"copy ID")

    # Start each case on the uncommitted row (3), just above HEAD (4).
    # Use different ancestors so a stale clipboard cannot pass the next case.
    down, up = "\x1b[B", "\x1b[A"
    shortcuts = [
        ("Ctrl+C", down * 2, "\x03"),
        ("c", down * 3, "c"),
    ]
    # Unix PTYs accept raw mouse and CSI-u sequences. ConPTY translates input
    # to Windows console events, so exercise the portable keys there.
    if os.name != "nt":
        shortcuts.extend([
            ("Command+C", click(7), "\x1b[99;9u"),
            ("Ctrl+Shift+C", click(8), "\x1b[99;6u"),
        ])
    for depth, (name, select, shortcut) in enumerate(shortcuts, 1):
        send(select + shortcut)
        read_until(stream, b"Copied commit ID")
        if clipboard() != commits[depth]:
            raise AssertionError(f"{name} did not copy the exact full ID of HEAD~{depth}")

        send(up * (depth + 1) + "\x03")
        read_until(stream, b"Uncommitted changes have no commit ID")
        if clipboard() != commits[depth]:
            raise AssertionError("copying an uncommitted row changed the clipboard")
        print(f"{name} passed (HEAD~{depth}, clipboard preserved on uncommitted row)")

    # Pane 2 copies the name of the selected branch instead of quitting.
    send("2/feature/copy\r\x03")
    read_until(stream, b"Copied branch name")
    if clipboard() != b"feature/copy-me":
        raise AssertionError("Ctrl+C in the Branches pane did not copy the branch name")
    print("Ctrl+C copied the branch name")
    # Outside panes 2 and 4 Ctrl+C must still exit. The terminal driver checks
    # that the process quits normally within the timeout.
    send("3\x03")


def exercise(binary, root):
    repo = root / "project"
    repo.mkdir()
    env = terminal_environment(root)

    def git(*args):
        return subprocess.check_output(
            ["git", "-c", "user.name=test", "-c", "user.email=t@example.invalid", *args],
            cwd=repo, env=env,
        )

    git("init", "-qb", "main")
    for i in range(5):
        (repo / "notes.txt").write_text(f"revision {i}\n", encoding="utf-8")
        git("add", "notes.txt")
        git("commit", "-qm", f"revision {i}")
    commits = git("rev-list", "HEAD").splitlines()
    git("branch", "feature/copy-me", "HEAD~4")
    (repo / "notes.txt").write_text("uncommitted\n", encoding="utf-8")
    terminal(binary, repo, env, lambda stream, send: check_copy(stream, send, commits))
    print("Ctrl+C quit from the Files pane")


if __name__ == "__main__":
    if os.getenv("BUSYGIT_TEST_DESKTOP_CLIPBOARD") != "1":
        sys.exit("Use an isolated desktop and set BUSYGIT_TEST_DESKTOP_CLIPBOARD=1")
    with tempfile.TemporaryDirectory() as temp:
        exercise(Path(sys.argv[1]).resolve(strict=True), Path(temp).resolve())
