#!/bin/bash
# Puts libmpv and everything it loads into build/libs as universal (Apple
# Silicon and Intel) libraries from conda-forge, which builds for macOS 11 and
# later. Homebrew's only run on the macOS of the Mac that installed them.
#
#   scripts/fetch_libs.sh
#
# The exact packages are listed in libs-osx-*.lock. To move to newer ones,
# make new environments with micromamba (CONDA_OVERRIDE_OSX=15.0, channel
# conda-forge only) and replace the lock files with
# `micromamba env export --explicit --md5`.
set -euo pipefail

cd "$(dirname "$0")/.."
MM=build/tools/bin/micromamba
MM_PKG=https://conda.anaconda.org/conda-forge/osx-arm64/micromamba-2.10.0-1.tar.bz2
MM_SHA256=9288bb5412a65b1f71ee0651292750fe53c91bd49561707a5d4d164d6afdeb6f

if [ ! -x "$MM" ]; then
  mkdir -p build/tools
  curl -fsSL "$MM_PKG" -o build/tools/micromamba.tar.bz2
  echo "$MM_SHA256  build/tools/micromamba.tar.bz2" | shasum -a 256 -c -
  tar -xjf build/tools/micromamba.tar.bz2 -C build/tools bin/micromamba
fi

rm -rf build/conda build/libs
for arch in arm64 64; do
  "$MM" create -y -q --no-rc -r "$PWD/build/conda/root" -p "$PWD/build/conda/osx-$arch" \
    --platform "osx-$arch" -f "scripts/libs-osx-$arch.lock"
done
python3 scripts/universal_libs.py build/conda build/libs
