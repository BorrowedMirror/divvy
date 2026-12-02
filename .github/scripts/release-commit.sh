#!/usr/bin/env bash
# Prints X.Y.Z[-PRE] when <commit> is a release commit: its subject is exactly "release: vX.Y.Z",
# with " (#N)" when the squash merge of a release pull request writes it, and the VERSION file and
# web/package.json at that commit hold the same version (make release stamps both). For any other
# commit it prints nothing. It fails when the subject names a version they don't hold.
#
# A release branch's own commit matches too, but it is never on master: tag-release.yml runs only
# for master, and release.yml refuses a tag that isn't on master. tag-release.yml uses this to
# decide what to tag, and release.yml to check a tag before building it.
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <commit>" >&2
  exit 2
fi

subject="$(git log -1 --format=%s "$1")"

if [[ ! "${subject}" =~ ^release:\ v((0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?)(\ \(#[0-9]+\))?$ ]]; then
  exit 0
fi
version="${BASH_REMATCH[1]}"

got="$(git show "$1:VERSION" | tr -d '[:space:]')"
if [[ "${got}" != "${version}" ]]; then
  echo "VERSION is ${got}, but \"${subject}\" releases ${version}" >&2
  exit 1
fi

got="$(git show "$1:web/package.json" | jq -r .version)"
if [[ "${got}" != "${version}" ]]; then
  echo "web/package.json is ${got}, but \"${subject}\" releases ${version}" >&2
  exit 1
fi

echo "${version}"
