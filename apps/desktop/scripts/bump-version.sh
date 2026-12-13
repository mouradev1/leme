#!/usr/bin/env bash
# Set the app version everywhere it is written down, before tagging a release.
#   scripts/bump-version.sh 0.5.0
# Changes files only: committing, tagging and pushing stay with you (the
# release workflow builds from the tag; see "Releasing" in the README).
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT=$(git rev-parse --show-toplevel)

NEW=${1:-}
NEW=${NEW#v}
if ! printf '%s' "$NEW" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
  echo "usage: $0 X.Y.Z   (e.g. 0.5.0 or 0.5.0-rc.1)" >&2
  exit 1
fi
OLD=$(python3 -c 'import json;print(json.load(open("wails.json"))["info"]["productVersion"])')
if [ "$OLD" = "$NEW" ]; then
  echo "already at $NEW"
  exit 0
fi

python3 - "$NEW" <<'EOF'
import json, sys
new = sys.argv[1]
p = "wails.json"
w = json.load(open(p))
w["info"]["productVersion"] = new
with open(p, "w") as f:
    json.dump(w, f, indent=2, ensure_ascii=False)
    f.write("\n")
EOF
# package.json and both version fields of package-lock.json, without touching dependencies.
(cd frontend && npm version "$NEW" --no-git-tag-version --allow-same-version >/dev/null)

# Plain-text mentions of the current version (perl -i works the same on macOS and Linux).
OLD_RE=$(printf '%s' "$OLD" | sed 's/\./\\./g')
perl -pi -e "s/^VERSION=\\\$\\{VERSION:-${OLD_RE}\\}/VERSION=\\\${VERSION:-${NEW}}/" build/linux/build.sh
perl -pi -e "s/\\bv${OLD_RE}\\b/v${NEW}/g" "$ROOT/README.md" "$ROOT/.github/ISSUE_TEMPLATE/bug_report.yml"

echo "version $OLD -> $NEW"
git -C "$ROOT" diff --stat
echo
echo "next: commit, then  git tag -a v$NEW -m \"v$NEW\" && git push origin main v$NEW"
