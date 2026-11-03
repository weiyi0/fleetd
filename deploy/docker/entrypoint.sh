#!/bin/sh
# Creates the server key on first start, then runs fleetd-server with the given command.
set -e
CONFIG=${FLEETD_CONFIG:-/etc/fleetd/server.yaml}
if [ "$1" = serve ] && [ ! -f /var/lib/fleetd/server.key ]; then
	fleetd-server -config "$CONFIG" keygen
fi
exec fleetd-server -config "$CONFIG" "$@"
