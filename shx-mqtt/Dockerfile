FROM docker.io/library/golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG BUILD_VERSION=dev
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${BUILD_VERSION}" -o /shx-mqtt ./cmd/shx-mqtt

# Runs as root: Supervisor writes /data/options.json with mode 0600.
FROM gcr.io/distroless/static-debian13:latest@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
ARG BUILD_VERSION=dev
ARG BUILD_ARCH
COPY --from=build /shx-mqtt /shx-mqtt
ENTRYPOINT ["/shx-mqtt"]
LABEL \
    io.hass.version="${BUILD_VERSION}" \
    io.hass.type="app" \
    io.hass.arch="${BUILD_ARCH}" \
    org.opencontainers.image.source="https://github.com/esukram/shx-mqtt" \
    org.opencontainers.image.licenses="MIT"
