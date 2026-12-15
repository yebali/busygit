"""Exercise the built binary on a disposable pseudo-terminal."""

import errno
import os
from pathlib import Path
import select
import signal
import subprocess
import sys
import tempfile
import time


def read_until(stream, expected):
    data = bytearray()
    deadline = time.monotonic() + 15
    while expected not in data:
        remaining = deadline - time.monotonic()
        if remaining <= 0 or not select.select([stream], [], [], remaining)[0]:
            break
        try:
            chunk = stream.recv(65536) if os.name == "nt" else stream.read(65536)
        except OSError as error:
            if error.errno != errno.EIO:
                raise
            break
        if not chunk:
            break
        data.extend(chunk)
    if expected not in data:
        raise AssertionError(f"missing {expected!r}, terminal tail {data[-1200:]!r}")
    return data


def interact(stream, send, color):
    frame = read_until(stream, b"Branches")
    if (b"38;2;" in frame) != color:
        raise AssertionError(f"unexpected foreground color mode: {frame[:600]!r}")
    send("/feature/demo\r ")
    read_until(stream, b"Moved to the")
    send("q")


def windows_terminal(binary, repo, env, interact):
    from winpty import PtyProcess

    process = PtyProcess.spawn([str(binary)], cwd=str(repo), env=env, dimensions=(40, 160))
    try:
        interact(process.fileobj, process.write)
        deadline = time.monotonic() + 10
        while process.isalive() and time.monotonic() < deadline:
            time.sleep(0.05)
        if process.exitstatus != 0:
            raise AssertionError(f"unexpected Windows process status {process.exitstatus}")
    finally:
        process.close(force=True)


def unix_terminal(binary, repo, env, interact):
    import fcntl
    import pty
    import struct
    import termios

    pid, fd = pty.fork()
    if pid == 0:
        try:
            fcntl.ioctl(1, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 160, 0, 0))
            os.chdir(repo)
            os.execve(binary, [str(binary)], env)
        finally:
            os._exit(127)
    try:
        with os.fdopen(fd, "rb", buffering=0, closefd=False) as stream:
            interact(stream, lambda s: os.write(fd, s.encode()))
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            done, status = os.waitpid(pid, os.WNOHANG)
            if done:
                pid = None
                if os.waitstatus_to_exitcode(status) != 0:
                    raise AssertionError(f"busygit exited with status {status}")
                break
            # Keep consuming the final redraw and terminal reset. A child writing
            # to a full PTY cannot exit until the terminal reads its output.
            if select.select([fd], [], [], 0.05)[0]:
                try:
                    if not os.read(fd, 65536):
                        time.sleep(0.01)
                except OSError as error:
                    if error.errno != errno.EIO:
                        raise
                    time.sleep(0.01)
        else:
            raise AssertionError("busygit did not quit")
    finally:
        if pid:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        os.close(fd)


terminal = windows_terminal if os.name == "nt" else unix_terminal


def terminal_environment(root, color=True):
    env = dict(os.environ, HOME=str(root), APPDATA=str(root / "config"),
               XDG_CONFIG_HOME=str(root / "config"), BUSYGIT_CD_FILE=str(root / "cd"),
               TERM="xterm-256color", COLORTERM="truecolor", GIT_CONFIG_NOSYSTEM="1",
               GIT_CONFIG_GLOBAL=str(root / "empty.gitconfig"), BUSYGIT_STEMS="box")
    if color:
        env.pop("NO_COLOR", None)
    else:
        env["NO_COLOR"] = "1"
    return env


def exercise(binary, root, color):
    repo, tree = root / "project", root / "한글 [work tree]"
    env = terminal_environment(root, color)
    subprocess.run(["git", "init", "-qb", "main", str(repo)], env=env, check=True)
    subprocess.run(["git", "-c", "user.name=test", "-c", "user.email=t@example.invalid",
                    "commit", "--allow-empty", "-qm", "initial"], cwd=repo, env=env, check=True)
    subprocess.run(["git", "worktree", "add", "-qb", "feature/demo", str(tree)],
                   cwd=repo, env=env, check=True)
    Path(env["BUSYGIT_CD_FILE"]).touch(mode=0o600, exist_ok=False)
    terminal(binary, repo, env, lambda stream, send: interact(stream, send, color))
    assert Path(env["BUSYGIT_CD_FILE"]).read_text(encoding="utf-8") == str(tree)


if __name__ == "__main__":
    binary = Path(sys.argv[1]).resolve(strict=True)
    for color in (True, False):
        with tempfile.TemporaryDirectory() as temp:
            exercise(binary, Path(temp).resolve(), color)
        print(f"terminal passed (color={color})")
