#!/usr/bin/env bash
set -euo pipefail

image=${1:?Usage: scripts/package-chart.sh IMAGE@sha256:DIGEST OUTPUT_DIR}
destination=${2:?Usage: scripts/package-chart.sh IMAGE@sha256:DIGEST OUTPUT_DIR}
if [[ ! $image =~ ^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[a-f0-9]{64}$ ]]; then
  echo 'Use a digest-pinned operator image reference' >&2
  exit 1
fi

mkdir -p "$destination"
destination=$(cd "$destination" && pwd)
cd "$(dirname "$0")/.."
staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
chart="$staging/nono-operator"
cp -R charts/nono-operator "$chart"
cp LICENSE "$chart/LICENSE"
sed "s|^operatorImage: .*|operatorImage: \"$image\"|" charts/nono-operator/values.yaml > "$chart/values.yaml"

helm lint --strict "$chart"
helm template nono-operator "$chart" --include-crds > "$staging/rendered.yaml"
if ! grep -Fxq "          image: \"$image\"" "$staging/rendered.yaml"; then
  echo 'The packaged Deployment does not use the requested image' >&2
  exit 1
fi
helm package "$chart" --destination "$destination"
