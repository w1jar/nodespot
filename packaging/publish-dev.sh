#!/bin/bash
# Publish a dev build (a test build of any branch that testers install by commit hash).
#
#   packaging/publish-dev.sh DEBS_DIR REPO_DIR
#       upload the three debs to the rolling GitHub pre-release "dev-builds",
#       add the build to REPO_DIR/dev/index.json (newest first), delete the
#       release assets of builds that dropped out, and sign the index
#   packaging/publish-dev.sh --index-only ASSETS_JSON DEBS_DIR REPO_DIR
#       the same without touching GitHub (for tests): ASSETS_JSON maps each deb
#       file name to its download URL, {"<file name>": "<url>", ...}
#
#   DEBS_DIR  directory with exactly one nodespot_*_<arch>.deb per arch
#             (arm64, amd64, armhf), all of the same dev version
#   REPO_DIR  checkout of the gh-pages branch; dev/index.json and
#             dev/index.json.sig are updated in place, the caller commits and pushes
#
# Environment:
#   BRANCH      branch that was built (required)
#   COMMIT      full 40-hex sha that was built (required)
#   SUBJECT     first line of the commit message (default empty)
#   NOTES       optional free text from the owner (default empty)
#   KEEP        builds kept in the index and on the release (default 10)
#   GPG_KEY_ID  key to sign with (default: first secret key in the keyring)
#   GNUPGHOME   keyring directory (default: gpg's default)
#   GH_REPO     owner/name of the repository holding the release (required
#               unless --index-only)
#   GH_TOKEN    token for gh (contents: write)
#
# Index format and the node side: docs/PLAN-dev-builds.md. The index is signed
# with the apt signing key; nodes verify it with the installed archive keyring.
set -euo pipefail

usage() { awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 2; }

TAG=dev-builds
ARCHES="arm64 amd64 armhf"
VERSION_RE='^[0-9]+\.[0-9]+\.[0-9]+~dev\.[0-9]+\.g[0-9a-f]{7,40}$'

ASSETS_JSON=""
case "${1:-}" in
-h | --help) usage ;;
--index-only) [ $# -eq 4 ] || usage; ASSETS_JSON=$2; shift 2 ;;
esac
[ $# -eq 2 ] || usage
DEBS_DIR=$1
REPO_DIR=$2

: "${BRANCH:?BRANCH is required}"
: "${COMMIT:?COMMIT is required}"
SUBJECT=${SUBJECT:-}
NOTES=${NOTES:-}
KEEP=${KEEP:-10}
[[ $COMMIT =~ ^[0-9a-f]{40}$ ]] || { echo "COMMIT must be a full 40-hex sha" >&2; exit 1; }
[[ $KEEP =~ ^[0-9]+$ && $KEEP -ge 1 ]] || { echo "KEEP must be a positive integer" >&2; exit 1; }
[ -n "$ASSETS_JSON" ] || : "${GH_REPO:?GH_REPO is required}"

# --- 1. check the debs ------------------------------------------------------
VERSION=""
declare -A DEB
for a in $ARCHES; do
	files=("$DEBS_DIR"/nodespot_*_"$a".deb)
	[ -e "${files[0]}" ] || files=()
	if [ ${#files[@]} -ne 1 ]; then
		echo "expected exactly one $a deb in $DEBS_DIR, found ${#files[@]}" >&2
		exit 1
	fi
	f=${files[0]}
	[ "$(dpkg-deb -f "$f" Package)" = nodespot ] || { echo "$f: Package is not nodespot" >&2; exit 1; }
	[ "$(dpkg-deb -f "$f" Architecture)" = "$a" ] || { echo "$f: wrong Architecture" >&2; exit 1; }
	v=$(dpkg-deb -f "$f" Version)
	[[ $v =~ $VERSION_RE ]] || { echo "$f: version '$v' is not a dev version" >&2; exit 1; }
	[ -z "$VERSION" ] || [ "$v" = "$VERSION" ] || { echo "$f: version '$v' differs from '$VERSION'" >&2; exit 1; }
	VERSION=$v
	DEB[$a]=$f
done
sha=${VERSION##*.g}
[[ $COMMIT == "$sha"* ]] || { echo "version $VERSION does not match commit $COMMIT" >&2; exit 1; }
echo "dev build $VERSION of $COMMIT ($BRANCH)"

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
URLS=$WORK/urls.json # {"<file name>": "<download url>"}

# --- 2. upload to the GitHub pre-release -------------------------------------
if [ -n "$ASSETS_JSON" ]; then
	cp "$ASSETS_JSON" "$URLS"
else
	if ! rel=$(gh api "repos/$GH_REPO/releases/tags/$TAG" 2>/dev/null); then
		echo "creating the $TAG pre-release"
		rel=$(gh api --method POST "repos/$GH_REPO/releases" \
			-f tag_name="$TAG" -f target_commitish="$COMMIT" -f name="Dev builds" \
			-f body="Rolling test builds of development branches. Installed from a node: Settings > Updates > Install a dev build. Not a release." \
			-F prerelease=true -f make_latest=false)
	fi
	rel_id=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])' <<<"$rel")
	assets=$(gh api --paginate "repos/$GH_REPO/releases/$rel_id/assets?per_page=100" | python3 -c '
import json, sys
dec = json.JSONDecoder(); s = sys.stdin.read().strip(); out = []
while s:
    o, n = dec.raw_decode(s); out += o; s = s[n:].lstrip()
print(json.dumps(out))')
	echo '{}' >"$URLS"
	for a in $ARCHES; do
		f=${DEB[$a]}
		name=$(basename "$f")
		# GitHub may rewrite characters in asset names (~ becomes .): match both spellings
		for id in $(python3 -c '
import json, sys
n = sys.argv[1]
print(*[x["id"] for x in json.loads(sys.stdin.read()) if x["name"] in (n, n.replace("~", "."))])' "$name" <<<"$assets"); do
			gh api --method DELETE "repos/$GH_REPO/releases/assets/$id"
		done
		resp=$(gh api --method POST -H "Content-Type: application/vnd.debian.binary-package" \
			--input "$f" "https://uploads.github.com/repos/$GH_REPO/releases/$rel_id/assets?name=$name")
		python3 -c '
import json, sys
d = json.loads(sys.argv[2]); u = json.load(open(sys.argv[1]))
u[sys.argv[3]] = d["browser_download_url"]
json.dump(u, open(sys.argv[1], "w"))' "$URLS" "$resp" "$name"
	done
fi

# --- 3. update dev/index.json -------------------------------------------------
mkdir -p "$REPO_DIR/dev"
INDEX=$REPO_DIR/dev/index.json
DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
export BRANCH COMMIT SUBJECT NOTES KEEP VERSION DATE
python3 - "$INDEX" "$URLS" "${DEB[arm64]}" "${DEB[amd64]}" "${DEB[armhf]}" <<'PY'
import hashlib, json, os, sys
index, urls_path, *debs = sys.argv[1:]
urls = json.load(open(urls_path))
try:
    builds = json.load(open(index))["builds"]
except FileNotFoundError:
    builds = []
entry = {
    "commit": os.environ["COMMIT"],
    "branch": os.environ["BRANCH"],
    "subject": os.environ["SUBJECT"],
    "notes": os.environ["NOTES"],
    "date": os.environ["DATE"],
    "version": os.environ["VERSION"],
    "debs": {},
}
for arch, path in zip(("arm64", "amd64", "armhf"), debs):
    data = open(path, "rb").read()
    entry["debs"][arch] = {
        "url": urls[os.path.basename(path)],
        "size": len(data),
        "sha256": hashlib.sha256(data).hexdigest(),
    }
builds = [entry] + [b for b in builds if b["commit"] != entry["commit"]]
builds = builds[: int(os.environ["KEEP"])]
tmp = index + ".tmp"
with open(tmp, "w") as f:
    json.dump({"builds": builds}, f, indent=2, ensure_ascii=False)
    f.write("\n")
os.replace(tmp, index)
PY

# --- 4. delete release assets the index no longer references -------------------
if [ -z "$ASSETS_JSON" ]; then
	assets=$(gh api --paginate "repos/$GH_REPO/releases/$rel_id/assets?per_page=100" | python3 -c '
import json, sys
dec = json.JSONDecoder(); s = sys.stdin.read().strip(); out = []
while s:
    o, n = dec.raw_decode(s); out += o; s = s[n:].lstrip()
print(json.dumps(out))')
	for id in $(python3 -c '
import json, sys
keep = {d["url"] for b in json.load(open(sys.argv[1]))["builds"] for d in b["debs"].values()}
print(*[x["id"] for x in json.loads(sys.stdin.read()) if x["browser_download_url"] not in keep])' "$INDEX" <<<"$assets"); do
		echo "deleting stale asset $id"
		gh api --method DELETE "repos/$GH_REPO/releases/assets/$id"
	done
fi

# --- 5. sign ------------------------------------------------------------------
key=()
[ -z "${GPG_KEY_ID:-}" ] || key=(--default-key "$GPG_KEY_ID")
gpg --batch --yes "${key[@]}" --detach-sign -o "$REPO_DIR/dev/index.json.sig" "$INDEX"
echo "published $INDEX"
