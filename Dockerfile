FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY . .
# Cross compiled on the platform of the builder: no emulation.
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /factowatch ./cmd/factowatch

FROM scratch
# To check who answers as api.github.com: scratch holds no certificate.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /factowatch /factowatch
# Every interface of the container, or the published port reaches nothing. What
# keeps the page local is the publishing on 127.0.0.1: see compose.yaml.
ENTRYPOINT ["/factowatch", "--listen", "0.0.0.0:8080"]
