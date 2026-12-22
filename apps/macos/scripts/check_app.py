#!/usr/bin/env python3
"""Stops a release that wouldn't open on some Mac it claims to run on: every
binary must run on the app's minimum macOS, and everything an architecture
loads must be in the app for that architecture.

    check_app.py "Wren TV.app"
"""
import os
import plistlib
import subprocess
import sys

ARCHS = ["arm64", "x86_64"]


def run(*args):
    return subprocess.run(args, capture_output=True, text=True).stdout


def version(v):
    return tuple(int(x) for x in (v + ".0").split(".")[:2])


def main(app):
    contents = os.path.join(app, "Contents")
    with open(os.path.join(contents, "Info.plist"), "rb") as f:
        lowest = version(plistlib.load(f)["LSMinimumSystemVersion"])
    frameworks = os.path.join(contents, "Frameworks")
    problems, count = [], 0

    for folder, _, files in os.walk(contents):
        for name in files:
            path = os.path.join(folder, name)
            if os.path.islink(path):
                continue
            with open(path, "rb") as f:
                if f.read(4) not in (b"\xca\xfe\xba\xbe", b"\xcf\xfa\xed\xfe"):
                    continue
            count += 1
            for arch in run("lipo", "-archs", path).split():
                words = run("vtool", "-arch", arch, "-show-build", path).split()
                key = "minos" if "minos" in words else "version"
                need = words[words.index(key) + 1]
                if version(need) > lowest:
                    problems.append(f"{name} ({arch}) needs macOS {need}")

    # Follow what each architecture loads, starting from the app itself.
    exe = os.path.join(contents, "MacOS", "Wren TV")
    for arch in ARCHS:
        queue, seen = [exe], set()
        while queue:
            path = queue.pop()
            if path in seen:
                continue
            seen.add(path)
            if arch not in run("lipo", "-archs", path).split():
                problems.append(f"{os.path.basename(path)} has no {arch} code")
                continue
            for line in run("otool", "-arch", arch, "-L", path).splitlines()[1:]:
                dep = line.strip().split(" (")[0]
                if dep.startswith(("/usr/lib/", "/System/")):
                    continue
                target = os.path.join(frameworks, dep[len("@rpath/"):])
                if dep.startswith("@rpath/") and os.path.exists(target):
                    queue.append(os.path.realpath(target))
                else:
                    problems.append(f"{os.path.basename(path)} ({arch}) can't find {dep}")

    if problems:
        sys.exit("\n".join(sorted(set(problems))))
    print(f"checked {count} binaries: all run on macOS {lowest[0]}.{lowest[1]}, on {' and '.join(ARCHS)}")


if __name__ == "__main__":
    main(os.path.realpath(sys.argv[1]))
