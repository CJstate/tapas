#!/bin/sh
# Print the image tag of a branch: every character a docker tag cannot hold
# becomes "-" (so feat/x is feat-x), leading dots and dashes go, and it is
# cut to 120 characters, so <tag>-<7-character commit> fits the 128 a tag
# may have. Two branches can share a tag (a/b and a-b); the commit tag
# still tells their images apart.
#
# Usage: scripts/build/branch-tag.sh <branch>
set -eu
branch=${1:?branch}
tag=$(printf '%s' "$branch" | LC_ALL=C tr -c 'A-Za-z0-9_.-' '-' | LC_ALL=C sed 's/^[.-]*//' | cut -c1-120)
echo "${tag:-branch}"
