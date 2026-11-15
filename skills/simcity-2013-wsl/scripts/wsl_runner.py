"""Run a command or a local Bash script on the SimCity 2013 WSL runner."""
import argparse
import os
from pathlib import Path
import re
import shlex
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cwd", help="existing WSL working directory")
    parser.add_argument("--script", type=Path, help="local Bash script to execute in WSL")
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    if bool(args.script) == bool(command):
        parser.error("supply either --script FILE or -- COMMAND [ARGS]")

    runner = os.environ.get("SC2013_WSL_RUNNER")
    if not runner:
        parser.error("set SC2013_WSL_RUNNER to the Windows SSH target or alias")
    distro = os.environ.get("SC2013_WSL_DISTRO", "Ubuntu-24.04")
    if not re.fullmatch(r"[A-Za-z0-9_.-]+", distro) or distro.startswith("-"):
        parser.error("SC2013_WSL_DISTRO must be a WSL distribution name")

    try:
        script = (
            args.script.read_bytes().replace(b"\r\n", b"\n")
            if args.script else ("exec " + shlex.join(command) + "\n").encode()
        )
        cwd = shlex.quote(args.cwd) if args.cwd else '"$HOME"'
        script = f"cd -- {cwd} || exit $?\n".encode() + script
        ssh = ["ssh", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
               "-o", "ConnectTimeout=8"]
        if key := os.environ.get("SC2013_WSL_SSH_KEY"):
            ssh.extend(("-i", str(Path(key).expanduser())))
        return subprocess.run(
            [*ssh, "--", runner, f"wsl.exe -d {distro} --exec bash -s"],
            input=script,
        ).returncode
    except OSError as error:
        parser.exit(1, f"{error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
