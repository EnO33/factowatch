#!/usr/bin/env bash
# Builds the binaries and the image of a version, and publishes them with --push.
# usage: IMAGE=<name> SOURCE=<repository URL> release.sh vX.Y.Z[-pre] [--push]
set -euo pipefail
cd "$(dirname "$0")/.."
: "${IMAGE:?}" "${SOURCE:?}"
tag=${1:-}
push=${2:-}
if ! [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ && ($push == "" || $push == --push) ]]; then
  echo "usage: release.sh vX.Y.Z[-pre] [--push]" >&2
  exit 2
fi
version=${tag#v}
dist=${DIST:-dist}

mkdir -p "$dist"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp LICENSE "$work"
for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
  CGO_ENABLED=0 GOOS=${platform%/*} GOARCH=${platform#*/} \
    go build -trimpath -ldflags="-s -w" -o "$work/factowatch" ./cmd/factowatch
  tar -czf "$dist/factowatch_${version}_${platform/\//_}.tar.gz" -C "$work" factowatch LICENSE
done
(cd "$dist" && sha256sum -- *.tar.gz >SHA256SUMS)

image=(--platform linux/amd64,linux/arm64 --label "org.opencontainers.image.source=$SOURCE"
  --tag "$IMAGE:$version")
release=(--verify-tag --generate-notes)
# Only a final version moves "latest".
if [[ $version == *-* ]]; then
  release+=(--prerelease)
else
  image+=(--tag "$IMAGE:latest")
fi
[[ -z $push ]] || image+=(--push)
docker buildx build "${image[@]}" .
[[ -z $push ]] || gh release create "$tag" "${release[@]}" "$dist"/*
