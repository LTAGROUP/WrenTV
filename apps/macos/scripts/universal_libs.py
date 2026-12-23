#!/usr/bin/env python3
"""Joins libmpv and everything it loads, from an Apple Silicon and an Intel
conda environment, into universal libraries that find each other by their own
folder.

    universal_libs.py <conda dir> <output dir>   # writes <out>/lib, <out>/include/mpv and <out>/ssl
"""
import os
import shutil
import subprocess
import sys
import tempfile

ARCHS = ["osx-arm64", "osx-64"]
SYSTEM = ("/usr/lib/", "/System/")


def run(*args):
    return subprocess.run(args, check=True, capture_output=True, text=True).stdout


def deps(path):
    """Install names this file loads, skipping its own id line."""
    own = run("otool", "-D", path).splitlines()[1:]
    names = [l.strip().split(" (")[0] for l in run("otool", "-L", path).splitlines()[1:]]
    return [n for n in names if n not in own]


def rpaths(path):
    lines = run("otool", "-l", path).splitlines()
    return [lines[i + 2].split()[1] for i, l in enumerate(lines) if l.strip() == "cmd LC_RPATH"]


def forget_prefix(path, prefix):
    """conda writes the folder it installed into inside some libraries, as the
    place to look for settings. Point those somewhere nobody can write to, so
    nothing on a user's Mac gets loaded from it (and the build folder's name
    isn't published)."""
    data = bytearray(open(path, "rb").read())
    old, new = prefix.encode(), b"/var/empty"
    if len(new) > len(old):
        sys.exit(f"{prefix} is too short a folder to rewrite")
    at = data.find(old)
    while at >= 0:
        end = data.index(0, at)
        value = new + bytes(data[at + len(old):end]).replace(old, new)
        data[at:end] = value + bytes(end - at - len(value))
        at = data.find(old, at + 1)
    open(path, "wb").write(data)


def collect(env, dest):
    lib = os.path.join(env, "lib")
    queue, seen = ["libmpv.2.dylib"], set()
    while queue:
        name = queue.pop()
        if name in seen:
            continue
        seen.add(name)
        copy = os.path.join(dest, name)
        shutil.copyfile(os.path.join(lib, name), copy)
        os.chmod(copy, 0o755)
        forget_prefix(copy, env)
        run("install_name_tool", "-id", "@rpath/" + name, copy)
        for dep in deps(copy):
            if dep.startswith(SYSTEM):
                continue
            base = os.path.basename(dep)
            if not os.path.exists(os.path.join(lib, base)):
                sys.exit(f"{name} loads {dep}, which isn't in {lib}")
            if dep != "@rpath/" + base:
                run("install_name_tool", "-change", dep, "@rpath/" + base, copy)
            queue.append(base)
        for r in set(rpaths(copy)):
            run("install_name_tool", "-delete_rpath", r, copy)
        run("install_name_tool", "-add_rpath", "@loader_path", copy)
    return seen


def main(conda, out):
    conda, out = os.path.abspath(conda), os.path.abspath(out)
    os.makedirs(os.path.join(out, "lib"))
    with tempfile.TemporaryDirectory() as tmp:
        found = {}
        for arch in ARCHS:
            os.mkdir(os.path.join(tmp, arch))
            found[arch] = collect(os.path.join(conda, arch), os.path.join(tmp, arch))
        names = set().union(*found.values())
        for name in sorted(names):
            # A library only one architecture uses stays single-architecture.
            thin = [os.path.join(tmp, a, name) for a in ARCHS if name in found[a]]
            run("lipo", "-create", *thin, "-output", os.path.join(out, "lib", name))
            # The edits above broke the signature, and macOS kills an app that
            # loads a library without a valid one. release.sh signs them again.
            run("codesign", "--force", "--sign", "-", os.path.join(out, "lib", name))
    os.symlink("libmpv.2.dylib", os.path.join(out, "lib", "libmpv.dylib"))
    shutil.copytree(os.path.join(conda, ARCHS[0], "include", "mpv"), os.path.join(out, "include", "mpv"))
    # The certificates OpenSSL trusts; its own path to them was removed above.
    os.mkdir(os.path.join(out, "ssl"))
    shutil.copyfile(os.path.join(conda, ARCHS[0], "ssl", "cacert.pem"), os.path.join(out, "ssl", "cacert.pem"))
    print(f"{len(names)} universal libraries in {out}/lib")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
