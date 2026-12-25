#!/bin/bash
# Copy the website into a checkout of the gh-pages branch.
#
#   packaging/website-sync.sh SITE_DIR REPO_DIR
#
# Only the site's own files are touched: *.html, favicon.svg and img/ (replaced
# as a whole, so a removed picture goes away). The apt repository and install.sh
# stay as they are.
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: website-sync.sh SITE_DIR REPO_DIR" >&2; exit 2; }
site=$1 repo=$2
[ -s "$site/index.html" ] || { echo "website-sync: no site in $site" >&2; exit 1; }

# index.html prints the fingerprint of the apt signing key: it must be the real one.
key=$repo/nodespot-archive-keyring.gpg
fpr=$(gpg --batch --show-keys --with-colons "$key" | awk -F: '$1=="fpr"{print $10; exit}')
if [ -z "$fpr" ] || ! grep -q "$fpr" "$site/index.html"; then
	echo "website-sync: index.html does not show the fingerprint of $key ($fpr)" >&2
	exit 1
fi

rm -rf -- "$repo/img"
cp -R -- "$site/img" "$repo/img"
cp -- "$site"/*.html "$site/favicon.svg" "$repo/"
echo "website-sync: copied $site"
