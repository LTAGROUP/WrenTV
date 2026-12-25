#!/usr/bin/env python3
"""Gives the Android, Mac and Windows apps a new version, and raises the build
numbers Android and the Mac update by. The Make a release workflow runs this.

    apps/bump_version.py 1.7.2

iPhone and Apple TV go out through TestFlight and keep their own. When every
app already has the version, nothing changes.
"""
import re
import sys
from pathlib import Path

APPS = Path(__file__).resolve().parent
# Each file's version, and the build number that goes up with it.
FILES = {
    "android/phone/build.gradle.kts": (r'(versionName = ")([\d.]+)(")', r"(versionCode = )(\d+)()"),
    "android/tv/build.gradle.kts": (r'(versionName = ")([\d.]+)(")', r"(versionCode = )(\d+)()"),
    "macos/project.yml": (r'(MARKETING_VERSION: ")([\d.]+)(")', r'(CURRENT_PROJECT_VERSION: ")(\d+)(")'),
    "windows/WrenTV/WrenTV.csproj": (r"(<Version>)([\d.]+)(</Version>)", None),
}


def number(v):
    return tuple(int(x) for x in v.split("."))


def find(pattern, text, name):
    found = re.findall(pattern, text)
    if len(found) != 1:
        sys.exit(f"{name}: expected one match for {pattern}, found {len(found)}")
    return found[0][1]


def main(new):
    if not re.fullmatch(r"(0|[1-9]\d*)(\.(0|[1-9]\d*)){2}", new):
        sys.exit(f"'{new}' isn't a version. Use three numbers, like 1.7.2.")
    writes = []
    for name, (version, build) in FILES.items():
        text = (APPS / name).read_bytes().decode()
        old = find(version, text, name)
        if number(old) > number(new):
            sys.exit(f"{name} is already {old}, which is higher than {new}.")
        if old == new:
            continue
        text = re.sub(version, rf"\g<1>{new}\g<3>", text)
        said = f"{name}: {old} -> {new}"
        if build:
            n = int(find(build, text, name))
            text = re.sub(build, rf"\g<1>{n + 1}\g<3>", text)
            said += f", build {n} -> {n + 1}"
        writes.append((APPS / name, text, said))
    # Only once every file is known to be fine.
    for path, text, said in writes:
        path.write_bytes(text.encode())
        print(said)
    if not writes:
        print(f"Every app is already {new}.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    main(sys.argv[1])
