#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
if [[ ${1:-} != --aliyun-login ]]; then
  exec python3 "$script_dir/release.py" "$@"
fi
shift

export -n ALIYUN_REGISTRY_USER ALIYUN_REGISTRY_PASSWORD
: "${ALIYUN_REGISTRY_USER:?Set ALIYUN_REGISTRY_USER in the aliyun-acr environment}"
: "${ALIYUN_REGISTRY_PASSWORD:?Set ALIYUN_REGISTRY_PASSWORD in the aliyun-acr environment}"
DOCKER_CONFIG=$(mktemp -d)
export DOCKER_CONFIG
trap 'rm -rf -- "$DOCKER_CONFIG"' EXIT
# Use the temporary config instead of auto-detecting a persistent credential helper.
registry=registry.cn-hangzhou.aliyuncs.com
printf '{"auths":{"%s":{}}}\n' "$registry" > "$DOCKER_CONFIG/config.json"
printf '%s\n' "$ALIYUN_REGISTRY_PASSWORD" | docker login "$registry" \
  --username "$ALIYUN_REGISTRY_USER" --password-stdin
unset ALIYUN_REGISTRY_USER ALIYUN_REGISTRY_PASSWORD
python3 "$script_dir/release.py" "$@"
