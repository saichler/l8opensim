#!/usr/bin/env bash
# Build the verifysim container image. Compiles a static Linux/amd64
# binary and bakes it into a non-root alpine image. Set PUSH=1 to push.
set -euo pipefail
cd "$(dirname "$0")"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o docker/verifysim ./cmd/verifysim
docker build --platform=linux/amd64 -t verifysim:latest -f docker/Dockerfile docker/
rm -f docker/verifysim
if [[ "${PUSH:-0}" == "1" ]]; then
  : "${REGISTRY:?set REGISTRY to push, e.g. registry.layer-8.dev:44443/opensim/verifysim}"
  docker tag verifysim:latest "$REGISTRY:latest"
  docker push "$REGISTRY:latest"
fi
echo "verifysim:latest built"
