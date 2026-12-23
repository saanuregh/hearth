"""Looks for traces of a real home in this repository, before it is pushed.

What to look for is read from the private repository that configures that home, and is never written down here:

    python3 scripts/private.py ~/dotfiles
"""

import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

# How a trace looks in the private repository.
SIGNS = {
    "hardware address": r"\b(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}\b",
    "address": r"\b(?:10|100|172|192)\.\d{1,3}\.\d{1,3}\.\d{1,3}\b",
    "tailnet": r"\b[\w-]+\.ts\.net\b",
    "email address": r"\b[\w.+-]+@[\w-]+\.[\w.]*\w",
    "device id": r"""\bdevice\s*=\s*["']([\w-]{12,})["']""",
    "host": r"\bhosts/(\w+-[\w-]*\d[\w-]*)",
    "coordinate": r"""(?i)(?:latitude|longitude|location)["']?\s*[:=][\s\["'(]*(-?\d{1,3}\.\d{3,})(?:[\s,;"']+(-?\d{1,3}\.\d{3,}))?""",
    "client id": r"""(?i)client[_-]?id["']?\s*[:=]\s*["']?([\w.-]{16,})""",
}
# Written for documentation, or the same in every home.
HARMLESS = re.compile(
    r"192\.0\.2\.\d+|198\.51\.100\.\d+|192\.168\.0\.0|10\.0\.0\.0|172\.16\.0\.0|100\.64\.0\.0|100\.100\.100\.100"
    r"|(?:00:){5}00|(?:ff:){5}ff|example\.ts\.net|tuya-device-id|git@github\.com|.*@example\.(?:com|org)|.*@users\.noreply\.github\.com",
    re.IGNORECASE,
)


def texts(folder):
    listed = subprocess.run(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"],
        cwd=folder,
        check=True,
        capture_output=True,
    ).stdout
    for name in filter(None, listed.decode().split("\0")):
        path = folder / name
        if path.is_file() and not path.is_symlink():
            try:
                yield name, path.read_text(encoding="utf-8")
            except UnicodeDecodeError:
                continue


def traces(private):
    found = {}
    for name, text in texts(private):
        for kind, sign in SIGNS.items():
            for match in re.finditer(sign, f"{name}\n{text}"):
                for trace in filter(None, match.groups() or [match.group()]):
                    if not HARMLESS.fullmatch(trace):
                        found[trace.lower()] = kind
    return found


def main():
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    wanted = traces(Path(sys.argv[1]).expanduser())
    if not wanted:
        raise SystemExit(
            f"{sys.argv[1]} holds nothing to look for, so this proves nothing"
        )
    pattern = re.compile(
        r"(?<![\w-])(?:"
        + "|".join(map(re.escape, sorted(wanted, key=len, reverse=True)))
        + r")(?![\w-])",
        re.IGNORECASE,
    )
    finds = 0
    for name, text in texts(ROOT):
        for number, line in enumerate(f"{name}\n{text}".splitlines()):
            for match in pattern.finditer(line):
                finds += 1
                print(
                    f"{name}:{number}: {wanted[match.group().lower()]} {match.group()}"
                )
    print(f"{finds} finds, looking for {len(wanted)} traces")
    return finds > 0


if __name__ == "__main__":
    sys.exit(main())
