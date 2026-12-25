#!/bin/bash
# Build/refresh the apt repository: the gh-pages branch of the code repository,
# served by GitHub Pages (packaging/apt-checkout.sh prepares the checkout).
#
#   packaging/publish-apt.sh DEBS_DIR REPO_DIR
#       add the new nodespot_*.deb files to the beta pool (what a vX.Y.Z tag does)
#   packaging/publish-apt.sh --promote VERSION REPO_DIR
#       move the already published debs of VERSION from the beta pool to the
#       stable pool (no rebuild: the tested package becomes the release)
#   packaging/publish-apt.sh --remove GLOB [--apply] REPO_DIR
#       delete beta-pool versions matching GLOB (a bash pattern on the Debian
#       version, for example '2.0.0~beta*'); a dry run unless --apply is given
#
#   DEBS_DIR  directory containing the new nodespot_*.deb files
#   REPO_DIR  checkout of the gh-pages branch (may be empty/new on the very first
#             release); updated in place, the caller commits and pushes
#
# Environment:
#   GPG_KEY_ID    key to sign with (default: first secret key in the keyring)
#   GNUPGHOME     keyring directory (default: gpg's default)
#   APT_URL       public base URL (default https://w1jar.github.io/nodespot)
#   KEEP          stable versions retained per architecture (default 5)
#   KEEP_BETA     beta versions retained per architecture and release line (X.Y),
#                 so 1.8.x builds never push out a 1.7.x one (default 2)
#   TAG           release tag (vX.Y.Z) for the release notes
#   CODE_DIR      checkout of the code repo, for the tag annotation and CHANGELOG.md
#                 (default: the repo containing this script)
#   NOTES_FILE    explicit release notes file (overrides TAG/CHANGELOG lookup)
#   REQUIRE_VERSION  with --remove: abort unless this version is still in the
#                 pool afterwards (a guard against emptying the repository)
#
# Two suites live in one repository:
#   beta    indexes all of pool/ (new builds in pool/beta, plus everything
#           promoted to pool/main)
#   stable  indexes pool/main only (promoted releases)
# Every version tag builds into pool/beta. Promotion moves the same files to
# pool/main, so a package is in one pool at a time and the beta suite still
# offers it. latest-beta.json is the newest version in the whole pool,
# latest.json the newest in pool/main.
# install.sh is only refreshed when the version being published is the newest in
# the whole pool (a backport must not revert it).
#
# Requires apt-ftparchive (apt-utils), gpg, dpkg-deb and python3.
set -euo pipefail

usage() { awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 2; }

MODE=add
PROMOTE_VERSION=""
REMOVE_GLOB=""
APPLY=0
args=()
while [ $# -gt 0 ]; do
	case "$1" in
	--promote) [ $# -ge 2 ] || usage; MODE=promote; PROMOTE_VERSION=${2#v}; shift 2 ;;
	--remove) [ $# -ge 2 ] || usage; MODE=remove; REMOVE_GLOB=$2; shift 2 ;;
	--apply) APPLY=1; shift ;;
	-h | --help) usage ;;
	*) args+=("$1"); shift ;;
	esac
done
case "$MODE" in
add) [ ${#args[@]} -eq 2 ] || usage; DEBS_DIR=$(cd "${args[0]}" && pwd); REPO_ARG=${args[1]} ;;
*) [ ${#args[@]} -eq 1 ] || usage; DEBS_DIR=""; REPO_ARG=${args[0]} ;;
esac
[ "$APPLY" -eq 0 ] || [ "$MODE" = remove ] || usage
if [ "$MODE" = promote ]; then
	[[ $PROMOTE_VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "publish-apt: --promote needs a version like 1.1.16 (got '$PROMOTE_VERSION')" >&2; exit 2; }
fi
if [ "$MODE" = remove ] && [ -z "$REMOVE_GLOB" ]; then echo "publish-apt: --remove needs a non-empty version glob" >&2; exit 2; fi
REPO_DIR=$(cd "$REPO_ARG" && pwd)
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
CODE_DIR=${CODE_DIR:-$(cd "$SCRIPT_DIR/.." && pwd)}
APT_URL=${APT_URL:-https://w1jar.github.io/nodespot}
APT_URL=${APT_URL%/}
KEEP=${KEEP:-5}
KEEP_BETA=${KEEP_BETA:-2}
ARCHES="arm64 amd64 armhf"
# armhf (32-bit, ARMv6 hard-float: Raspberry Pi Zero W and other 32-bit boards)
# is published like the other architectures. Releases made while armhf was not
# built have no armhf deb; promoting such a version still works (arm64 and
# amd64 are required, armhf is moved when it is there).
OPTIONAL_ARCHES="armhf"
INDEX_ARCHES="$ARCHES"
COMPONENT=main
POOL_STABLE=pool/main/a/nodespot
POOL_BETA=pool/beta/a/nodespot

for t in apt-ftparchive gpg dpkg-deb python3; do
	command -v "$t" >/dev/null || { echo "publish-apt: missing required tool: $t" >&2; exit 1; }
done

key=${GPG_KEY_ID:-}
if [ -z "$key" ]; then
	key=$(gpg --batch --list-secret-keys --with-colons | awk -F: '$1=="fpr"{print $10; exit}')
fi
[ -n "$key" ] || { echo "publish-apt: no GPG secret key available (set GPG_KEY_ID / import the signing key)" >&2; exit 1; }

cd "$REPO_DIR"

mkdir -p "$POOL_STABLE" "$POOL_BETA"

# newest version in a pool directory ("" when empty)
newest_in() {
	local best="" f v
	for f in "$@"; do
		[ -e "$f" ] || continue
		v=$(dpkg-deb -f "$f" Version)
		if [ -z "$best" ] || dpkg --compare-versions "$v" gt "$best"; then best=$v; fi
	done
	printf '%s' "$best"
}
# deb of VERSION for ARCH in POOL ("" when there is none)
deb_of() { # deb_of POOL VERSION ARCH
	local f
	for f in "$1"/nodespot_*_"$3".deb; do
		[ -e "$f" ] || continue
		if [ "$(dpkg-deb -f "$f" Version)" = "$2" ]; then printf '%s' "$f"; return 0; fi
	done
	return 0
}

released=""
case "$MODE" in
add)
	# --- 1. add the new packages (always to the beta pool) ----------------------
	n=0
	for f in "$DEBS_DIR"/nodespot_*.deb; do
		[ -e "$f" ] || continue
		v=$(dpkg-deb -f "$f" Version)
		arch=$(dpkg-deb -f "$f" Architecture)
		case " $ARCHES " in
		*" $arch "*) ;;
		*)
			echo "publish-apt: $f is $arch, which is not published; skipping it" >&2
			continue
			;;
		esac
		if [ -n "$(deb_of "$POOL_STABLE" "$v" "$arch")" ]; then
			echo "publish-apt: $v ($arch) is already promoted to stable; refusing to publish another build of it" >&2
			exit 1
		fi
		cp -f "$f" "$POOL_BETA/"
		if [ -z "$released" ] || dpkg --compare-versions "$v" gt "$released"; then released=$v; fi
		n=$((n + 1))
	done
	[ "$n" -gt 0 ] || { echo "publish-apt: no nodespot_*.deb in $DEBS_DIR" >&2; exit 1; }
	echo "publish-apt: added $n package(s) to the beta pool, version $released"
	;;
promote)
	# --- 1. move the published debs of the version from the beta to the stable pool
	released=$PROMOTE_VERSION
	missing=""
	moves=0
	for arch in $ARCHES; do
		if [ -n "$(deb_of "$POOL_BETA" "$released" "$arch")" ]; then
			moves=$((moves + 1))
		elif [ -z "$(deb_of "$POOL_STABLE" "$released" "$arch")" ]; then
			case " $OPTIONAL_ARCHES " in
			*" $arch "*) echo "publish-apt: note: $released has no $arch package (built before $arch was published)" >&2 ;;
			*) missing="$missing $arch" ;;
			esac
		fi
	done
	if [ -n "$missing" ]; then
		echo "publish-apt: $released is not published in the beta suite for:$missing (nothing promoted)" >&2
		echo "publish-apt: tag v$released first and wait for the Release workflow to finish" >&2
		exit 1
	fi
	if [ "$moves" -eq 0 ]; then
		echo "publish-apt: $released is already in the stable suite: nothing to do"
		exit 0
	fi
	for arch in $ARCHES; do
		src=$(deb_of "$POOL_BETA" "$released" "$arch")
		[ -n "$src" ] || continue
		if [ -n "$(deb_of "$POOL_STABLE" "$released" "$arch")" ]; then
			echo "publish-apt: $released ($arch) is already in stable; dropping the beta copy"
			rm -f -- "$src"
		else
			echo "publish-apt: promoting $src"
			mv -f -- "$src" "$POOL_STABLE/"
		fi
	done
	;;
remove)
	# --- 1. delete beta-pool versions matching the glob (stable is never touched)
	matches=()
	for f in "$POOL_BETA"/nodespot_*.deb; do
		[ -e "$f" ] || continue
		v=$(dpkg-deb -f "$f" Version)
		# shellcheck disable=SC2053 # the glob is the point
		if [[ $v == $REMOVE_GLOB ]]; then matches+=("$f"); fi
	done
	echo "publish-apt: ${#matches[@]} beta-pool package(s) match '$REMOVE_GLOB' (the stable pool is never touched):"
	for f in "${matches[@]}"; do echo "  $f ($(dpkg-deb -f "$f" Version))"; done
	# what would remain
	remaining=()
	for f in "$POOL_STABLE"/nodespot_*.deb "$POOL_BETA"/nodespot_*.deb; do
		[ -e "$f" ] || continue
		skip=0
		for m in "${matches[@]}"; do [ "$f" != "$m" ] || skip=1; done
		[ "$skip" -eq 1 ] || remaining+=("$f")
	done
	if [ "${#remaining[@]}" -eq 0 ]; then
		echo "publish-apt: refusing: nothing would be left in the pool" >&2
		exit 1
	fi
	if [ -n "${REQUIRE_VERSION:-}" ]; then
		found=0
		for f in "${remaining[@]}"; do [ "$(dpkg-deb -f "$f" Version)" != "$REQUIRE_VERSION" ] || found=1; done
		if [ "$found" -eq 0 ]; then
			echo "publish-apt: refusing: $REQUIRE_VERSION would no longer be in the pool (publish it first, or fix the glob)" >&2
			exit 1
		fi
		echo "publish-apt: $REQUIRE_VERSION stays in the pool"
	fi
	if [ "$APPLY" -ne 1 ]; then
		echo "publish-apt: dry run, nothing changed (use --apply to delete)"
		exit 0
	fi
	for f in "${matches[@]}"; do rm -f -- "$f"; done
	# republish the newest remaining version as such (refreshes install.sh and the notes)
	released=$(newest_in "${remaining[@]}")
	;;
esac

# --- 2. retention, per architecture and pool directory -------------------------
# stable: the newest $KEEP versions. beta: the newest $KEEP_BETA of each release
# line (X.Y). The pools are separate, so unpromoted builds never push a release
# out, and the lines are separate, so a 1.7.x build waiting for its promotion is
# not pruned by newer 1.8.x ones. The version just added or promoted is never
# pruned, whatever its age. Every checkout downloads the whole pool, so its size
# is what makes the Release, Promote and Pages runs slow.
if [ "$MODE" != remove ]; then
	for pool in "$POOL_STABLE" "$POOL_BETA"; do
		for arch in $ARCHES; do
			files=()
			versions=()
			for f in "$pool"/nodespot_*_"$arch".deb; do
				[ -e "$f" ] || continue
				files+=("$f")
				versions+=("$(dpkg-deb -f "$f" Version)")
			done
			# selection sort, newest first (dpkg version order, so 0.10.0 > 0.9.0 and ~ works)
			count=${#files[@]}
			for ((i = 0; i < count; i++)); do
				best=$i
				for ((j = i + 1; j < count; j++)); do
					if dpkg --compare-versions "${versions[j]}" gt "${versions[best]}"; then best=$j; fi
				done
				if [ "$best" -ne "$i" ]; then
					tf=${files[i]}; files[i]=${files[best]}; files[best]=$tf
					tv=${versions[i]}; versions[i]=${versions[best]}; versions[best]=$tv
				fi
			done
			declare -A kept=() # versions seen so far, per group
			for ((i = 0; i < count; i++)); do
				group=all
				max=$KEEP
				if [ "$pool" = "$POOL_BETA" ]; then
					group=$(cut -d. -f1,2 <<<"${versions[i]}") # 1.8.5 -> 1.8
					max=$KEEP_BETA
				fi
				kept[$group]=$((${kept[$group]:-0} + 1))
				[ "${kept[$group]}" -gt "$max" ] || continue
				[ "${versions[i]}" != "$released" ] || continue
				echo "publish-apt: pruning ${files[i]}"
				rm -f -- "${files[i]}"
			done
		done
	done
fi

newest_stable=$(newest_in "$POOL_STABLE"/nodespot_*.deb)
newest_all=$(newest_in "$POOL_STABLE"/nodespot_*.deb "$POOL_BETA"/nodespot_*.deb)
[ -n "$newest_stable" ] || echo "publish-apt: note: no stable version in the pool yet"

# --- 3. install.sh is refreshed only for the newest version in the pool -------
# (a 1.0.x backport published after 1.1.x must not revert it). Promotion never
# refreshes it (it was refreshed when the version was published to beta). The
# README, licence, SECURITY.md and issue forms live on main, not here.
sync_root=0
if [ "$MODE" = promote ]; then
	echo "publish-apt: promotion: not refreshing install.sh"
elif dpkg --compare-versions "$released" ge "$newest_all"; then
	sync_root=1
else
	echo "publish-apt: $released is older than the newest version in the pool ($newest_all): not refreshing install.sh"
fi
touch .nojekyll # serve dotfiles and paths verbatim

# --- 4. package indexes and signed Release, per suite --------------------------
conf=$(mktemp)
trap 'rm -f "$conf"' EXIT
publish_suite() { # publish_suite SUITE POOLROOT
	local suite=$1 root=$2 arch d
	for arch in $INDEX_ARCHES; do
		d="dists/$suite/$COMPONENT/binary-$arch"
		mkdir -p "$d"
		apt-ftparchive --arch "$arch" packages "$root" >"$d/Packages"
		gzip -9nkf "$d/Packages"
	done
	cat >"$conf" <<EOC
APT::FTPArchive::Release::Origin "nodespot";
APT::FTPArchive::Release::Label "nodespot";
APT::FTPArchive::Release::Suite "$suite";
APT::FTPArchive::Release::Codename "$suite";
APT::FTPArchive::Release::Architectures "$INDEX_ARCHES";
APT::FTPArchive::Release::Components "$COMPONENT";
APT::FTPArchive::Release::Description "nodespot packages for Debian 12 (bookworm), Debian 13 (trixie) and Raspberry Pi OS ($suite)";
EOC
	apt-ftparchive -c "$conf" release "dists/$suite" >"dists/$suite/Release.new"
	mv -f "dists/$suite/Release.new" "dists/$suite/Release"
	rm -f "dists/$suite/InRelease" "dists/$suite/Release.gpg"
	gpg --batch --yes --default-key "$key" --clearsign -o "dists/$suite/InRelease" "dists/$suite/Release"
	gpg --batch --yes --default-key "$key" --armor --detach-sign -o "dists/$suite/Release.gpg" "dists/$suite/Release"
}
publish_suite stable pool/main
publish_suite beta pool

# --- 5. public key -----------------------------------------------------------
gpg --batch --yes --export "$key" >nodespot-archive-keyring.gpg
gpg --batch --yes --armor --export "$key" >nodespot-archive-keyring.asc
fpr=$(gpg --batch --with-colons --fingerprint "$key" | awk -F: '$1=="fpr"{print $10; exit}')

# --- 6. latest.json / latest-beta.json (version, release notes, date) ----------
# Notes of a version: NOTES_FILE or the tag annotation (only for the version
# being released), else its CHANGELOG section ("## [1.1.16]"). When nothing is
# found the notes already in the json for the same version are kept.
tag_version=""
[ -z "${TAG:-}" ] || tag_version=${TAG#v}
notes_for() { # notes_for VERSION
	local v=$1 notes=""
	if [ "$v" = "$released" ]; then
		if [ -n "${NOTES_FILE:-}" ] && [ -f "$NOTES_FILE" ]; then
			notes=$(cat "$NOTES_FILE")
		elif [ "$v" = "$tag_version" ] && [ -d "$CODE_DIR/.git" ]; then
			# only an annotated tag has its own text: for a lightweight tag
			# %(contents) is the commit message ("Merge pull request ...")
			if [ "$(git -C "$CODE_DIR" cat-file -t "refs/tags/$TAG" 2>/dev/null || true)" = tag ]; then
				notes=$(git -C "$CODE_DIR" tag -l --format='%(contents)' "$TAG" 2>/dev/null || true)
			fi
		fi
	fi
	if [ -z "${notes//[[:space:]]/}" ] && [ -f "$CODE_DIR/CHANGELOG.md" ]; then
		# section "## [X.Y.Z] ..." or "## X.Y.Z ..." up to the next "## "
		notes=$(awk -v v="$v" '
			/^## / { if (on) exit; line=$0; gsub(/[\[\]]/, "", line); split(line, p, " "); if (p[2] == v) { on=1; next } }
			on { print }' "$CODE_DIR/CHANGELOG.md")
	fi
	printf '%s' "$notes"
}
write_latest() { # write_latest FILE VERSION
	local file=$1 v=$2
	[ -n "$v" ] || return 0
	JSON_FILE=$file VERSION_NEWEST=$v NOTES=$(notes_for "$v") python3 -I - <<'EOPY'
import json, os, datetime
path, version = os.environ["JSON_FILE"], os.environ["VERSION_NEWEST"]
notes = os.environ.get("NOTES", "").strip()
date = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d")
try:
    with open(path) as f:
        old = json.load(f)
except (OSError, ValueError):
    old = {}
if old.get("version") == version:
    # same version as before: keep its date, and its notes if none were found
    date = old.get("date") or date
    notes = notes or (old.get("notes") or "").strip()
with open(path + ".new", "w") as f:
    print(json.dumps({"version": version, "notes": notes, "date": date}, indent=2), file=f)
os.replace(path + ".new", path)
EOPY
}
write_latest latest.json "$newest_stable"
write_latest latest-beta.json "$newest_all"

# --- 7. install script --------------------------------------------------------
# The web page next to it (index.html, img/) is website/, which
# .github/workflows/website.yml copies here.
# The script already defaults to the standard URL; rewrite it if APT_URL differs.
if [ "$sync_root" -eq 1 ] || [ ! -f install.sh ]; then
	sed "s|https://w1jar.github.io/nodespot|$APT_URL|g" "$SCRIPT_DIR/install.sh" >install.sh
	chmod 0755 install.sh
fi
touch .nojekyll
# Google Search Console ownership check for the site; keep it on every publish.
printf 'google-site-verification: googlea00e63412378cd8b.html' >googlea00e63412378cd8b.html
echo "publish-apt: repository updated (released $released, stable ${newest_stable:-none}, beta channel $newest_all, key $fpr)"
