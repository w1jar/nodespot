#!/bin/sh
# prerm for nodespot. POSIX sh; safe to run repeatedly.
set -e

DATADIR=/var/lib/nodespot
FW_MARKER="$DATADIR/.firewalld-rule-added"

# The setup hotspot: stop it and delete its profile and firewall zone, so a
# removed package leaves no open access point behind.
remove_hotspot() {
	command -v nmcli >/dev/null 2>&1 || return 0
	nmcli connection down id nodespot-hotspot >/dev/null 2>&1 || true
	nmcli connection delete id nodespot-hotspot >/dev/null 2>&1 || true
	if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		if firewall-cmd --permanent --get-zones 2>/dev/null | tr ' ' '\n' | grep -qx nodespot-hotspot; then
			firewall-cmd --permanent --delete-zone=nodespot-hotspot >/dev/null 2>&1 || true
			firewall-cmd --reload >/dev/null 2>&1 || true
		fi
	fi
}

# remove_iax_firewalld_rule drops the incoming AllStar link rule nodespot
# may have enabled (the service file goes with the package).
remove_iax_firewalld_rule() {
	if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		if firewall-cmd --permanent --query-service=nodespot-iax >/dev/null 2>&1; then
			firewall-cmd --permanent --remove-service=nodespot-iax >/dev/null 2>&1 || true
		fi
		if firewall-cmd --query-service=nodespot-iax >/dev/null 2>&1; then
			firewall-cmd --remove-service=nodespot-iax >/dev/null 2>&1 || true
		fi
	elif command -v firewall-offline-cmd >/dev/null 2>&1; then
		firewall-offline-cmd --remove-service=nodespot-iax >/dev/null 2>&1 || true
	fi
}

remove_firewalld_rule() {
	[ -e "$FW_MARKER" ] || return 0
	if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		firewall-cmd --permanent --remove-service=nodespot >/dev/null 2>&1 || true
		firewall-cmd --reload >/dev/null 2>&1 || true
		echo "nodespot: removed the firewalld rule for the 'nodespot' service."
	elif command -v firewall-offline-cmd >/dev/null 2>&1; then
		firewall-offline-cmd --remove-service=nodespot >/dev/null 2>&1 || true
	fi
	rm -f "$FW_MARKER"
}

case "$1" in
remove | deconfigure)
	if [ -d /run/systemd/system ]; then
		systemctl stop nodespot-node.service >/dev/null 2>&1 || true
		systemctl disable nodespot-node.service >/dev/null 2>&1 || true
		systemctl disable --now nodespot-ambe.service >/dev/null 2>&1 || true
		systemctl stop nodespot-ambe-vocoder.socket >/dev/null 2>&1 || true
		systemctl disable --now nodespot-firstrun.service >/dev/null 2>&1 || true
		systemctl stop nodespot-dv.service >/dev/null 2>&1 || true
		systemctl disable nodespot-dv.service >/dev/null 2>&1 || true
		systemctl stop nodespot-wifi-watchdog.timer nodespot-wifi-watchdog.service >/dev/null 2>&1 || true
		systemctl disable nodespot-wifi-watchdog.timer >/dev/null 2>&1 || true
		systemctl stop nodespot.service nodespot-helper.service nodespot-helper.socket >/dev/null 2>&1 || true
		systemctl disable nodespot.service nodespot-helper.socket >/dev/null 2>&1 || true
	fi
	# So that the package enables them again when it is installed again.
	rm -f "$DATADIR/.node-enabled" "$DATADIR/.ambe-enabled"
	remove_hotspot
	remove_iax_firewalld_rule
	remove_firewalld_rule
	;;
upgrade)
	# Back to a version without the AMBE server: it would go on running and
	# keep the stick that the node opens itself there. The next upgrade enables
	# it again.
	if [ -n "${2:-}" ] && [ -d /run/systemd/system ] && dpkg --compare-versions "$2" lt 1.9.0~; then
		systemctl disable --now nodespot-ambe.service >/dev/null 2>&1 || true
		systemctl stop nodespot-ambe-vocoder.socket >/dev/null 2>&1 || true
		rm -f "$DATADIR/.ambe-enabled"
	fi
	;;
failed-upgrade) ;;
*)
	echo "prerm called with unknown argument '$1'" >&2
	exit 1
	;;
esac

exit 0
