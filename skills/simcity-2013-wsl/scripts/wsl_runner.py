"""Run a command or a local Bash script in the project's WSL workspace."""

import argparse
import os
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cwd", help="working directory relative to the WSL project")
    parser.add_argument("--distro", default=os.environ.get("SC2013_WSL_DISTRO"),
                        help="override the WSL distribution in the runner profile")
    parser.add_argument("--script", metavar="FILE", help="local Bash script, or - for stdin")
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    if bool(args.script) == bool(command):
        parser.error("supply either --script FILE or -- COMMAND [ARGS]")

    runner = ["runner", "wsl"]
    for option, value in (("--cwd", args.cwd), ("--distro", args.distro), ("--script", args.script)):
        if value:
            runner.extend((option, value))
    if command:
        runner.extend(("--", *command))
    try:
        return subprocess.run(runner).returncode
    except OSError as error:
        parser.exit(1, f"{error}\n")


if __name__ == "__main__":
    raise SystemExit(main())
