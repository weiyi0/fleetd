#!/bin/sh
# Builds the admin UI and static Linux binaries into bin/.
#   VERSION=0.3.0 deploy/build.sh                 amd64 and arm64
#   VERSION=0.3.0 ARCHES=amd64 deploy/build.sh    one architecture
# With a release version and release.key present (or RELEASE_KEY=path), agents are also signed
# into bin/fleetd-agent-<version>-<arch>.release for upload in the admin page.
set -e
cd "$(dirname "$0")/.."
VERSION=${VERSION:-0.0.0-dev}
ARCHES=${ARCHES:-amd64 arm64}
KEY=${RELEASE_KEY:-release.key}
LDFLAGS="-s -w -X github.com/weiyi0/fleetd/proto.Version=$VERSION"

(cd web && npm ci && npm run build)
mkdir -p bin
for arch in $ARCHES; do
	GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags="$LDFLAGS" -o bin/fleetd-server-$arch ./server/cmd/fleetd-server
	GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags="$LDFLAGS" -o bin/fleetd-agent-$arch ./agent/cmd/fleetd-agent
	if [ "$VERSION" != "0.0.0-dev" ] && [ -f "$KEY" ]; then
		go run ./server/cmd/fleetd-release sign -key "$KEY" -version "$VERSION" -arch "$arch" \
			-o "bin/fleetd-agent-$VERSION-$arch.release" "bin/fleetd-agent-$arch"
	fi
done
ls -l bin
