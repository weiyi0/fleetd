# fleetd-server image: admin UI + API + agent endpoint.
# Agents are not built here: upload signed agent releases from the admin page (see README).

FROM node:24-alpine AS web
WORKDIR /src
COPY web/package.json web/package-lock.json web/
RUN cd web && npm ci
COPY web/ web/
RUN mkdir -p server/internal/server/webdist && cd web && npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/server/internal/server/webdist/ server/internal/server/webdist/
ARG VERSION=0.0.0-dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/weiyi0/fleetd/proto.Version=${VERSION}" \
      -o /out/fleetd-server ./server/cmd/fleetd-server

FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 fleetd \
    && mkdir -p /var/lib/fleetd && chown fleetd /var/lib/fleetd
COPY --from=build /out/fleetd-server /usr/local/bin/fleetd-server
COPY deploy/docker/entrypoint.sh /entrypoint.sh
USER fleetd
VOLUME /var/lib/fleetd
EXPOSE 8480
ENTRYPOINT ["/entrypoint.sh"]
CMD ["serve"]
