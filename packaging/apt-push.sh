#!/bin/bash
# Publish the apt repository checkout DIR (packaging/apt-checkout.sh) as the
# gh-pages branch.
#
#   packaging/apt-push.sh DIR MESSAGE
#
# gh-pages has no history: every publish replaces the branch with one commit that
# holds the current files. With a history the branch kept every deb ever
# published (3.6 GB in the first four weeks), and every plain clone of the
# repository downloaded them. The debs of older versions are on the GitHub
# releases page.
#
# The push only goes through if gh-pages is still the commit that was checked
# out, so a publish that happened in between is never overwritten.
set -euo pipefail

[ $# -eq 2 ] && [ -n "$2" ] || { echo "usage: apt-push.sh DIR MESSAGE" >&2; exit 2; }
cd "$1"
message=$2

git config user.name "nodespot-release"
git config user.email "noreply@users.noreply.github.com"
git add -A

old=$(git rev-parse --verify --quiet HEAD || true) # "" on the very first publish
if [ -n "$old" ] && git diff --cached --quiet && ! git cat-file commit "$old" | sed '/^$/q' | grep -q '^parent '; then
	echo "nothing to publish"
	exit 0
fi

tree=$(git write-tree)
# never replace the site with an empty or broken one
for f in dists/beta/InRelease dists/beta/Release.gpg nodespot-archive-keyring.gpg latest-beta.json; do
	git cat-file -e "$tree:$f" 2>/dev/null || { echo "apt-push: $f is missing: not publishing" >&2; exit 1; }
done
new=$(git commit-tree "$tree" -m "$message") # no parent
git push --force-with-lease="gh-pages:$old" origin "$new:refs/heads/gh-pages"
echo "apt-push: gh-pages is now $new (was ${old:-new})"
