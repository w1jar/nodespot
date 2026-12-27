#!/bin/bash
# Build the nodespot SD card image: the official Raspberry Pi OS Lite image with
# nodespot installed, and sudo without a password.
#
#   packaging/image/build.sh [--arch arm64|armhf] [--deb FILE] [--channel stable|beta] OUT_DIR
#
#   --arch       arm64 (default): the 64-bit image. armhf: the 32-bit one, for the
#                boards that cannot run it (Pi Zero W, 1 and 2).
#   --deb FILE   install this package (a branch build) instead of the one in the
#                apt repository. The node still gets its updates from there.
#   --channel    update channel of the image (default stable)
#
# Writes to OUT_DIR:
#   nodespot-VERSION-ARCH.img.xz
#   image.json   sizes and checksums, for packaging/image/manifest.py
#
# Needs root, loop devices, about 5 GB of space, curl, python3, xz and zerofree;
# on a machine that cannot run the image's programs also qemu-user-static with
# binfmt. See docs/IMAGE.md.
set -euo pipefail

usage() { awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 2; }
say() { echo "image: $*"; }
die() { echo "image: error: $*" >&2; exit 1; }

DEB="" CHANNEL=stable ARCH=arm64
while [ $# -gt 0 ]; do
	case "$1" in
	--arch) [ $# -ge 2 ] || usage; ARCH=$2; shift 2 ;;
	--deb) [ $# -ge 2 ] || usage; DEB=$2; shift 2 ;;
	--channel) [ $# -ge 2 ] || usage; CHANNEL=$2; shift 2 ;;
	-*) usage ;;
	*) break ;;
	esac
done
[ $# -eq 1 ] || usage
case "$CHANNEL" in stable | beta) ;; *) usage ;; esac
case "$ARCH" in arm64 | armhf) ;; *) usage ;; esac
[ "$(id -u)" -eq 0 ] || die "run as root"
[ -z "$DEB" ] || { [ "$(dpkg-deb -f "$DEB" Package)/$(dpkg-deb -f "$DEB" Architecture)" = "nodespot/$ARCH" ] || die "$DEB is not the $ARCH nodespot package"; }
for t in curl python3 xz zerofree sfdisk losetup; do command -v "$t" >/dev/null || die "missing tool: $t"; done

HERE=$(cd "$(dirname "$0")" && pwd)
OS_LIST=${OS_LIST:-https://downloads.raspberrypi.com/os_list_imagingutility_v4.json}
# A downloaded stock image (.img.xz) to use instead of fetching it; it must
# still be the one in the list.
BASE_XZ=${BASE_XZ:-}
APT_URL=${APT_URL:-https://w1jar.github.io/nodespot}
mkdir -p "$1"
OUT=$(cd "$1" && pwd)
WORK=$(mktemp -d "$OUT/work.XXXXXX")
ROOT=$WORK/root
LOOP=""
cleanup() {
	set +e
	for m in dev/pts dev proc sys run tmp; do mountpoint -q "$ROOT/$m" && umount "$ROOT/$m"; done
	mountpoint -q "$ROOT" && umount "$ROOT"
	[ -z "$LOOP" ] || losetup -d "$LOOP"
	# never delete through a mount that did not go away
	mountpoint -q "$ROOT" || rm -rf --one-file-system -- "$WORK"
}
trap cleanup EXIT

# --- the official image ----------------------------------------------------
say "reading the list of official images"
curl -fsSL --retry 3 -o "$WORK/os_list.json" "$OS_LIST"
python3 -I "$HERE/manifest.py" base "$WORK/os_list.json" "$ARCH" >"$WORK/base.env"
# shellcheck disable=SC1091
. "$WORK/base.env" # BASE_URL BASE_SIZE BASE_SHA256 BASE_DATE BASE_XZ_SIZE
if [ -z "$BASE_XZ" ]; then
	BASE_XZ=$WORK/base.img.xz
	say "downloading $BASE_URL"
	curl -fsSL --retry 3 -o "$BASE_XZ" "$BASE_URL"
fi
[ "$(stat -c %s "$BASE_XZ")" = "$BASE_XZ_SIZE" ] || die "the downloaded image has the wrong size"
IMG=$WORK/image.img
xz -dc -T0 "$BASE_XZ" >"$IMG"
[ "$(sha256sum "$IMG" | cut -d' ' -f1)" = "$BASE_SHA256" ] || die "the official image does not match its checksum"
say "checksum of the official image is right"

# --- mount the root partition (the second one) -----------------------------
# By offset: partition devices of a loop device do not exist everywhere. The
# boot partition is not touched.
read -r START SIZE < <(sfdisk --json "$IMG" | python3 -I -c '
import json, sys
t = json.load(sys.stdin)["partitiontable"]
p = t["partitions"]
assert len(p) == 2 and p[1]["type"] == "83", "unexpected partitions"
print(p[1]["start"] * t["sectorsize"], p[1]["size"] * t["sectorsize"])')
LOOP=$(losetup -f --show -o "$START" --sizelimit "$SIZE" "$IMG")
mkdir "$ROOT"
mount "$LOOP" "$ROOT"
free=$(df --output=avail -m "$ROOT" | tail -1)
say "$free MB free in the image"
[ "$free" -ge 150 ] || die "too little space left in the official image"

# --- install nodespot -------------------------------------------------------
# /run and /tmp of the build are not the image's: without /run/systemd/system
# the package knows that systemd does not run and starts nothing.
mount -t proc proc "$ROOT/proc"
mount -t sysfs -o ro sysfs "$ROOT/sys"
mount --bind /dev "$ROOT/dev"
mount --bind /dev/pts "$ROOT/dev/pts"
mount -t tmpfs tmpfs "$ROOT/run"
mount -t tmpfs tmpfs "$ROOT/tmp"
mv "$ROOT/etc/resolv.conf" "$WORK/resolv.conf" 2>/dev/null || true
cp -L /etc/resolv.conf "$ROOT/etc/resolv.conf"
printf '#!/bin/sh\nexit 101\n' >"$ROOT/usr/sbin/policy-rc.d"
chmod 0755 "$ROOT/usr/sbin/policy-rc.d"
in_image() { env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin HOME=/root LC_ALL=C.UTF-8 DEBIAN_FRONTEND=noninteractive ${https_proxy:+https_proxy="$https_proxy"} "$@"; }
in_image chroot "$ROOT" /bin/true || die "this machine cannot run $ARCH programs (qemu-user-static with binfmt is missing)"
[ "$(in_image chroot "$ROOT" dpkg --print-architecture)" = "$ARCH" ] || die "the official image is not $ARCH"

install -d "$ROOT/usr/share/keyrings"
curl -fsSL --retry 3 -o "$ROOT/usr/share/keyrings/nodespot-archive-keyring.gpg" "$APT_URL/nodespot-archive-keyring.gpg"
# The key must be the one the website prints.
fpr=$(gpg --batch --show-keys --with-colons "$ROOT/usr/share/keyrings/nodespot-archive-keyring.gpg" | awk -F: '$1=="fpr"{print $10; exit}')
{ [ -n "$fpr" ] && grep -q "$fpr" "$HERE/../../website/index.html"; } || die "unexpected signing key ($fpr)"
chmod 0644 "$ROOT/usr/share/keyrings/nodespot-archive-keyring.gpg"
# The same line install.sh writes.
echo "deb [signed-by=/usr/share/keyrings/nodespot-archive-keyring.gpg] $APT_URL $CHANNEL main" >"$ROOT/etc/apt/sources.list.d/nodespot.list"
if [ -n "$DEB" ]; then
	cp "$DEB" "$ROOT/tmp/nodespot.deb"
	in_image NODESPOT_INSTALLER=1 chroot "$ROOT" apt-get install -y -q --no-install-recommends /tmp/nodespot.deb
else
	in_image chroot "$ROOT" apt-get update -q -o Dir::Etc::sourcelist=sources.list.d/nodespot.list -o Dir::Etc::sourceparts=- -o APT::Get::List-Cleanup=0
	in_image NODESPOT_INSTALLER=1 chroot "$ROOT" apt-get install -y -q --no-install-recommends nodespot
fi
# shellcheck disable=SC2016
VERSION=$(in_image chroot "$ROOT" dpkg-query -W -f '${Version}' nodespot)
[ -f "$ROOT/lib/systemd/system/nodespot-firstrun.service" ] || die "nodespot $VERSION has no first run; the image needs 1.8.10 or later"

# The package only enables its units while systemd runs, and not on a later
# upgrade either.
UNITS="nodespot.service nodespot-helper.socket nodespot-node.service nodespot-ambe.service nodespot-wifi-watchdog.timer nodespot-firstrun.service"
# shellcheck disable=SC2086
in_image chroot "$ROOT" systemctl enable $UNITS
touch "$ROOT/var/lib/nodespot/.node-enabled" "$ROOT/var/lib/nodespot/.ambe-enabled"

# The image is for nodespot alone, so the web page is on port 80, and with it
# HTTPS on 443. The same three things as install.sh with NODESPOT_PORT=80 (its
# own function writes the drop-in): the port, the right to use it, and where
# "Move back" in Settings goes.
CONF=$ROOT/etc/nodespot/nodespot.conf
sed -i 's/^listen = :8080$/listen = :80/' "$CONF"
grep -qx 'listen = :80' "$CONF" || die "cannot set the web port"
DROPIN_DIR=$ROOT/etc/systemd/system/nodespot.service.d
# shellcheck disable=SC2034 # used by write_dropin
DROPIN=$DROPIN_DIR/port80.conf
eval "$(sed -n '/^write_dropin() {$/,/^}$/p' "$HERE/../install.sh")"
write_dropin
grep -q '^AmbientCapabilities=CAP_NET_BIND_SERVICE$' "$DROPIN" || die "cannot allow port 80"
install -d -m 0700 "$ROOT/var/lib/nodespot-webport"
echo ":8080" >"$ROOT/var/lib/nodespot-webport/previous-listen"

# sudo does not ask for the password (Raspberry Pi OS itself does): the image
# is for a node that one person runs. The shell installer changes nothing
# about sudo on a computer that is already in use.
SUDOERS=$ROOT/etc/sudoers.d/010_nodespot-nopasswd
echo '%sudo ALL=(ALL:ALL) NOPASSWD: ALL' >"$SUDOERS"
chmod 0440 "$SUDOERS"
in_image chroot "$ROOT" visudo -cq || die "the sudo rule is not valid"

# --- mark the image ---------------------------------------------------------
install -d -m 0755 "$ROOT/var/lib/nodespot-firstrun"
printf '{"nodespot":"%s","os":"%s","built":"%s"}\n' "$VERSION" "$BASE_DATE" "$(date -u +%F)" >"$ROOT/var/lib/nodespot-firstrun/image.json"
: >"$ROOT/var/lib/nodespot-firstrun/pending"

# --- clean up ---------------------------------------------------------------
in_image chroot "$ROOT" apt-get clean
rm -rf "$ROOT"/var/lib/apt/lists/* "$ROOT"/var/cache/apt/*.bin "$ROOT/usr/sbin/policy-rc.d" "$ROOT/etc/resolv.conf"
rm -f "$ROOT/var/log/dpkg.log" "$ROOT/var/log/alternatives.log" "$ROOT"/var/log/apt/*
if [ -e "$WORK/resolv.conf" ] || [ -L "$WORK/resolv.conf" ]; then mv "$WORK/resolv.conf" "$ROOT/etc/resolv.conf"; fi
for m in tmp run dev/pts dev sys proc; do umount "$ROOT/$m"; done

# --- checks -----------------------------------------------------------------
# Every card gets its own identity and accounts.
[ "$(cat "$ROOT/etc/machine-id")" = uninitialized ] || die "the image has a machine ID"
for f in "$ROOT"/etc/ssh/ssh_host_*_key "$ROOT"/var/lib/nodespot/nodespot.db "$ROOT"/var/lib/nodespot/*.key "$ROOT"/var/lib/nodespot/*.pem "$ROOT"/etc/nodespot/node.json; do
	[ ! -e "$f" ] || die "${f#"$ROOT"} must not be in the image"
done
for u in $UNITS; do
	[ -n "$(find "$ROOT/etc/systemd/system" -name "$u" -type l)" ] || die "$u is not enabled"
done

# --- pack -------------------------------------------------------------------
umount "$ROOT"
e2fsck -fp "$LOOP" >/dev/null || [ $? -le 1 ] || die "the file system of the image is damaged"
zerofree "$LOOP"
losetup -d "$LOOP"
LOOP=""
NAME=nodespot-${VERSION//\~/-}-$ARCH.img.xz
say "compressing $NAME"
xz -T0 "-${XZ_LEVEL:-6}" -c "$IMG" >"$OUT/$NAME"
python3 -I - "$OUT/image.json" "$ARCH" "$NAME" "$VERSION" "$BASE_DATE" "$(stat -c %s "$IMG")" "$(sha256sum "$IMG" | cut -d' ' -f1)" "$(stat -c %s "$OUT/$NAME")" "$(sha256sum "$OUT/$NAME" | cut -d' ' -f1)" <<'P'
import json, sys
out, arch, name, version, os_date, size, sha, xz_size, xz_sha = sys.argv[1:]
json.dump({"arch": arch, "file": name, "version": version, "os_date": os_date, "extract_size": int(size), "extract_sha256": sha,
           "image_download_size": int(xz_size), "image_download_sha256": xz_sha}, open(out, "w"), indent=2)
P
say "done: $OUT/$NAME ($(($(stat -c %s "$OUT/$NAME") / 1000000)) MB)"
