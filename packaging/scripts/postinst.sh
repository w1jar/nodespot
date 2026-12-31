#!/bin/sh
# postinst for nodespot. POSIX sh; safe to run repeatedly.
set -e

DATADIR=/var/lib/nodespot
FW_MARKER="$DATADIR/.firewalld-rule-added"
FW_SUM="$DATADIR/.firewalld-service-sum"
FW_SERVICE_FILE=/usr/lib/firewalld/services/nodespot.xml
NODE_MARKER="$DATADIR/.node-enabled"
AMBE_MARKER="$DATADIR/.ambe-enabled"
LISTEN_MARKER="$DATADIR/.listen-moved"
SYSTEMD_DIR=/etc/systemd/system

# Timing notes (Raspberry Pi 3): every firewall-cmd call starts Python
# (~1 s), a firewalld reload takes several seconds, runuser/su start a PAM
# session. An upgrade therefore skips everything that is already in place and
# restarts nodespot.service LAST, so the web interface is back as early as
# possible and the upgrade's own journal stays short.
FIRST_INSTALL=

have_systemd() { [ -d /run/systemd/system ]; }

configure_user() {
	if ! getent passwd nodespot >/dev/null 2>&1; then
		if getent group nodespot >/dev/null 2>&1; then
			adduser --system --ingroup nodespot --home "$DATADIR" --no-create-home \
				--gecos "nodespot web control panel" --shell /usr/sbin/nologin nodespot
		else
			adduser --system --group --home "$DATADIR" --no-create-home \
				--gecos "nodespot web control panel" --shell /usr/sbin/nologin nodespot
		fi
	fi
	# 0751: other users may open a file here by name but not list the
	# directory. Only the public radioid.net lists (user.csv and nxdn.csv, 0644), the
	# hamdb.org callsign cache (hamdb-cache.json, 0644), the AllStar node
	# list (astdb.txt, 0644) and a copy of the favorites (favorites.json, 0644)
	# are meant for that: nodespot-node reads them for the status display and
	# the rooms on a YSF radio. The database and every other file
	# stay 0600/0640.
	install -d -m 0751 -o nodespot -g nodespot "$DATADIR"
	for f in "$DATADIR/user.csv" "$DATADIR/user.csv.meta" "$DATADIR/nxdn.csv" "$DATADIR/hamdb-cache.json" "$DATADIR/astdb.txt" "$DATADIR/favorites.json"; do
		[ -f "$f" ] && chmod 0644 "$f"
	done
	# The host lists folder: nodespot-node reads the lists in it. Older
	# versions created it 0750 (umask 0027), which the node could not enter.
	[ ! -d "$DATADIR/hostlists" ] || chmod 0755 "$DATADIR/hostlists"
}

# The native node runs as its own user, so it never gets access to
# /var/lib/nodespot. It owns /etc/nodespot/node.json (0600: it holds network
# passwords) and gets the SHARI's devices through 60-nodespot-node.rules. The
# nodespot user joins its group to reach the control socket (mode 0660,
# /run/nodespot-node/control.sock).
configure_node_user() {
	if ! getent passwd nodespot-node >/dev/null 2>&1; then
		if getent group nodespot-node >/dev/null 2>&1; then
			adduser --system --ingroup nodespot-node --home /nonexistent --no-create-home \
				--gecos "nodespot native node" --shell /usr/sbin/nologin nodespot-node
		else
			adduser --system --group --home /nonexistent --no-create-home \
				--gecos "nodespot native node" --shell /usr/sbin/nologin nodespot-node
		fi
	fi
	if getent group audio >/dev/null 2>&1 && ! id -nG nodespot-node | tr ' ' '\n' | grep -qx audio; then
		adduser nodespot-node audio >/dev/null
	fi
	# The I2C display (/dev/i2c-N, group i2c on Raspberry Pi OS). Other
	# systems have no such group; create it so the udev rule has one.
	if ! getent group i2c >/dev/null 2>&1; then
		addgroup --system i2c >/dev/null 2>&1 || groupadd --system i2c >/dev/null 2>&1 || true
	fi
	if getent group i2c >/dev/null 2>&1 && ! id -nG nodespot-node | tr ' ' '\n' | grep -qx i2c; then
		adduser nodespot-node i2c >/dev/null
	fi
	# The Pi's serial port (an SA818 on the UART: SHARI PiHat, Pi Zero board).
	if getent group dialout >/dev/null 2>&1 && ! id -nG nodespot-node | tr ' ' '\n' | grep -qx dialout; then
		adduser nodespot-node dialout >/dev/null
	fi
	# The Pi's GPIO chips (group gpio on Raspberry Pi OS): GPIO 19 resets a
	# K4H818 module on the SHARI RevK PiHat. Other systems have no such group.
	if getent group gpio >/dev/null 2>&1 && ! id -nG nodespot-node | tr ' ' '\n' | grep -qx gpio; then
		adduser nodespot-node gpio >/dev/null
	fi
	if ! id -nG nodespot | tr ' ' '\n' | grep -qx nodespot-node; then
		adduser nodespot nodespot-node >/dev/null
	fi
	# The node writes its config next to nodespot.conf (atomically, so it needs
	# the directory); everyone else keeps read access.
	install -d -m 0775 -o root -g nodespot-node /etc/nodespot
	for f in /etc/nodespot/node.json /etc/nodespot/sa818.json; do
		[ -e "$f" ] || continue
		chown nodespot-node:nodespot-node "$f"
		chmod 0600 "$f"
	done
	if command -v udevadm >/dev/null 2>&1; then
		udevadm control --reload >/dev/null 2>&1 || true
		udevadm trigger --action=change --subsystem-match=hidraw --subsystem-match=tty --subsystem-match=i2c-dev >/dev/null 2>&1 || true
	fi
}

# The AMBE server's own user: it opens the sticks (group dialout), and
# /var/lib/nodespot-ambe is its. The panel's user joins its group to reach the
# control socket (/run/nodespot-ambe/control.sock).
configure_ambe_user() {
	if ! getent passwd nodespot-ambe >/dev/null 2>&1; then
		if getent group nodespot-ambe >/dev/null 2>&1; then
			adduser --system --ingroup nodespot-ambe --home /nonexistent --no-create-home \
				--gecos "nodespot AMBE server" --shell /usr/sbin/nologin nodespot-ambe
		else
			adduser --system --group --home /nonexistent --no-create-home \
				--gecos "nodespot AMBE server" --shell /usr/sbin/nologin nodespot-ambe
		fi
	fi
	if ! id -nG nodespot | tr ' ' '\n' | grep -qx nodespot-ambe; then
		adduser nodespot nodespot-ambe >/dev/null
	fi
}

# Before 1.9 the software vocoder was md380-emu's own service and, for the
# second timeslot, a unit that the helper wrote. The AMBE server runs its own
# now. md380-emu's service is turned off only if nodespot set it up, which its
# drop-in tells (internal/helper/vocoder.go).
stop_old_vocoders() {
	if [ -e "$SYSTEMD_DIR/nodespot-vocoder2.service" ]; then
		systemctl stop nodespot-vocoder2.service >/dev/null 2>&1 || true
		rm -f "$SYSTEMD_DIR/nodespot-vocoder2.service" /run/nodespot/vocoder2
		systemctl daemon-reload || true
	fi
	if [ -e "$SYSTEMD_DIR/md380-emu.service.d/nodespot.conf" ]; then
		systemctl disable --now md380-emu.service >/dev/null 2>&1 || true
	fi
}

# mark_listen_moved OLD: 1.9.2 moved Listen from the Dashboard's tiles to the
# header. An upgrade from an older version leaves a mark: the Dashboard says so
# until someone presses Got it, which removes the mark (it is in the nodespot
# user's own directory). A new install has nothing to say.
mark_listen_moved() {
	[ -n "$1" ] || return 0
	if dpkg --compare-versions "$1" lt '1.9.2~'; then
		touch "$LISTEN_MARKER" 2>/dev/null || true
	fi
}

# Everything the restart of nodespot.service depends on. daemon-reload is fast
# and needed in case unit files changed.
prepare_services() {
	have_systemd || return 0
	systemctl daemon-reload || true
	if [ -n "$FIRST_INSTALL" ]; then
		systemctl enable nodespot-helper.socket nodespot.service >/dev/null 2>&1 || true
	fi
	# The setup hotspot watchdog (it does nothing without NetworkManager and
	# a WiFi device). Enabled on first install only, so an admin who disabled
	# the timer keeps it off; started on every configure to run the new code.
	if [ -n "$FIRST_INSTALL" ]; then
		systemctl enable nodespot-wifi-watchdog.timer >/dev/null 2>&1 || true
	fi
	if systemctl is-enabled nodespot-wifi-watchdog.timer >/dev/null 2>&1; then
		systemctl restart nodespot-wifi-watchdog.timer >/dev/null 2>&1 || true
	fi
	# 3.0 replaced the digital voice engine with the native node: stop the
	# old engine if it is still running from before the upgrade.
	if systemctl is-active nodespot-dv.service >/dev/null 2>&1 || systemctl is-enabled nodespot-dv.service >/dev/null 2>&1; then
		systemctl disable --now nodespot-dv.service >/dev/null 2>&1 || true
	fi
	# The AMBE server comes before the node, which uses it, and like it is
	# enabled once. The first time the node may have the stick open that the
	# server takes over, so it stops for that.
	if [ ! -e "$AMBE_MARKER" ]; then
		systemctl stop nodespot-node.service >/dev/null 2>&1 || true
		stop_old_vocoders
		systemctl enable nodespot-ambe.service >/dev/null 2>&1 || true
		touch "$AMBE_MARKER" 2>/dev/null || true
	fi
	if systemctl is-enabled nodespot-ambe.service >/dev/null 2>&1; then
		systemctl restart nodespot-ambe.service >/dev/null 2>&1 || echo "nodespot: warning: could not start nodespot-ambe.service (see: journalctl -u nodespot-ambe)"
	fi
	# The native node is enabled once (first install, or the upgrade that
	# brings it), so an admin who disabled it keeps it off; an enabled node
	# runs the new binary after an upgrade.
	if [ ! -e "$NODE_MARKER" ]; then
		systemctl enable nodespot-node.service >/dev/null 2>&1 || true
		touch "$NODE_MARKER" 2>/dev/null || true
	fi
	if systemctl is-enabled nodespot-node.service >/dev/null 2>&1; then
		systemctl restart nodespot-node.service >/dev/null 2>&1 || echo "nodespot: warning: could not start nodespot-node.service (see: journalctl -u nodespot-node)"
	fi
	# Restart (not just start) so an upgrade runs the new helper binary.
	systemctl stop nodespot-helper.service >/dev/null 2>&1 || true
	systemctl restart nodespot-helper.socket || echo "nodespot: warning: could not start nodespot-helper.socket"
}

# The LAST step: the web interface is down only for the restart itself.
restart_app() {
	have_systemd || return 0
	systemctl restart nodespot.service || echo "nodespot: warning: could not start nodespot.service (see: journalctl -u nodespot)"
}

fw_service_sum() {
	cksum <"$FW_SERVICE_FILE" 2>/dev/null | awk '{print $1 ":" $2}'
}

# conf_port [KEY]: TCP port of KEY ("listen" by default) in the [server] section
# of nodespot.conf (":8080" or "addr:port"); 8080 when unset or invalid.
# conf_port https_listen prints nothing when https_listen is unset or invalid.
conf_port() {
	l=$(awk -v key="${1:-listen}" '
		/^[ \t]*\[/ { sec = ($0 ~ /^[ \t]*\[server\][ \t]*$/); next }
		sec && /^[ \t]*[;#]/ { next }
		sec { i = index($0, "="); if (i == 0) next
			k = substr($0, 1, i - 1); gsub(/[ \t]/, "", k)
			if (k == key) { val = substr($0, i + 1); sub(/[ \t]*[;#].*$/, "", val); gsub(/^[ \t]+|[ \t]+$/, "", val); out = val } }
		END { print out }' "${NODESPOT_CONF:-/etc/nodespot/nodespot.conf}" 2>/dev/null || true)
	p=${l##*:}
	d=8080
	[ "${1:-listen}" = listen ] || d=
	case "$p" in
	'' | *[!0-9]* | 0*) p=$d ;;
	esac
	[ -z "$p" ] || { [ "${#p}" -le 5 ] && [ "$p" -le 65535 ]; } || p=$d
	printf '%s\n' "$p"
}

# https_port: the HTTPS port: https_listen when set, else 443 when the web port
# is 80 and 8443 otherwise (the same rule as the server).
https_port() {
	hp=$(conf_port https_listen)
	if [ -z "$hp" ]; then
		if [ "$(conf_port)" = 80 ]; then hp=443; else hp=8443; fi
	fi
	printf '%s\n' "$hp"
}

# Port 8080 uses the packaged firewalld service "nodespot"; any other port is
# opened directly (--add-port).
configure_firewalld() {
	command -v firewall-cmd >/dev/null 2>&1 || return 0
	port=$(conf_port)
	if [ "$port" = 8080 ]; then
		fw_query=--query-service=nodespot fw_add=--add-service=nodespot fw_what="service 'nodespot'"
	else
		fw_query=--query-port=$port/tcp fw_add=--add-port=$port/tcp fw_what="port"
	fi
	sum=$(fw_service_sum)
	# Fast path on upgrade (1 firewall-cmd call, no reload): the rule is
	# already active (port 8080: and the service definition is unchanged).
	if [ -z "$FIRST_INSTALL" ] && firewall-cmd "$fw_query" >/dev/null 2>&1; then
		if [ "$port" != 8080 ]; then
			return 0
		elif [ -n "$sum" ] && [ "$sum" = "$(cat "$FW_SUM" 2>/dev/null)" ]; then
			return 0
		fi
	fi
	firewall-cmd --state >/dev/null 2>&1 || return 0
	# Reload so firewalld knows the service definition shipped by this package.
	firewall-cmd --reload >/dev/null 2>&1 || true
	if firewall-cmd --permanent "$fw_query" >/dev/null 2>&1; then
		[ -z "$sum" ] || echo "$sum" >"$FW_SUM" 2>/dev/null || true
		return 0
	fi
	if firewall-cmd --permanent "$fw_add" >/dev/null 2>&1 && firewall-cmd --reload >/dev/null 2>&1; then
		touch "$FW_MARKER"
		[ -z "$sum" ] || echo "$sum" >"$FW_SUM" 2>/dev/null || true
		echo "nodespot: firewalld is running: opened TCP $port ($fw_what, permanent)."
	else
		echo "nodespot: warning: firewalld is running but opening TCP $port failed;"
		echo "nodespot:   run: firewall-cmd --permanent $fw_add && firewall-cmd --reload"
	fi
}

# The packaged service "nodespot" already covers the default HTTPS port 8443
# next to 8080; with any other web port the HTTPS port is opened by number too.
configure_firewalld_https() {
	command -v firewall-cmd >/dev/null 2>&1 || return 0
	hp=$(https_port)
	if [ "$hp" = 8443 ] && [ "$(conf_port)" = 8080 ]; then
		return 0
	fi
	if [ -z "$FIRST_INSTALL" ] && firewall-cmd --query-port="$hp/tcp" >/dev/null 2>&1; then
		return 0
	fi
	firewall-cmd --state >/dev/null 2>&1 || return 0
	if firewall-cmd --permanent --query-port="$hp/tcp" >/dev/null 2>&1; then
		return 0
	fi
	if firewall-cmd --permanent --add-port="$hp/tcp" >/dev/null 2>&1 && firewall-cmd --reload >/dev/null 2>&1; then
		echo "nodespot: firewalld is running: opened TCP $hp (HTTPS, permanent)."
	else
		echo "nodespot: warning: firewalld is running but opening TCP $hp (HTTPS) failed;"
		echo "nodespot:   run: firewall-cmd --permanent --add-port=$hp/tcp && firewall-cmd --reload"
	fi
}

first_install_message() {
	ip=$(hostname -I 2>/dev/null | awk '{print $1}')
	[ -n "$ip" ] || ip=$(hostname 2>/dev/null || echo localhost)
	n=0
	while [ "$n" -lt 60 ] && [ ! -s "$DATADIR/nodespot.db" ]; do
		[ "$n" -ne 3 ] || echo "nodespot: waiting for nodespot to start (up to a minute on slow boards)..."
		sleep 1
		n=$((n + 1))
	done
	port=$(conf_port)
	if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
		G=$(printf '\033[1;32m') Y=$(printf '\033[1;33m') R=$(printf '\033[0m')
	else
		G='' Y='' R=''
	fi
	printf '\n%snodespot: installed.%s\n' "$G" "$R"
	printf 'nodespot: open this page and sign in:\n'
	printf '    %shttp://%s:%s%s\n' "$Y" "$ip" "$port" "$R"
	nodespot admin list 2>/dev/null | sed 's/^/nodespot: /'
	echo
}

case "$1" in
configure)
	[ -n "$2" ] || FIRST_INSTALL=1
	configure_user
	configure_node_user
	configure_ambe_user
	mark_listen_moved "$2"
	prepare_services
	configure_firewalld
	configure_firewalld_https
	restart_app
	# install.sh prints the address itself once everything (the port) is
	# done, so it sets NODESPOT_INSTALLER=1 to keep this one from showing early.
	if [ -z "$2" ] && [ -z "${NODESPOT_INSTALLER:-}" ]; then
		first_install_message
	fi
	;;
abort-upgrade | abort-remove | abort-deconfigure) ;;
*)
	echo "postinst called with unknown argument '$1'" >&2
	exit 1
	;;
esac

exit 0
