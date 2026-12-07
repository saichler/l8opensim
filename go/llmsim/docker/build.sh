#!/usr/bin/env bash
# Builds and pushes the llmsim image: ./build.sh [tag]  (default latest, amd64)
set -e
TAG="${1:-latest}"
IMAGE="${IMAGE:-registry.layer-8.dev:44443/probler/llmsim}"
cd "$(dirname "$0")"
trap 'rm -rf llmsim profiles recorded' EXIT
(cd ../.. && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o llmsim/docker/llmsim ./llmsim/cmd/llmsim)
cp -r ../profiles profiles
cp -r ../scenarios/recorded recorded
docker buildx build --platform linux/amd64 -t "${IMAGE}:${TAG}" --push .
