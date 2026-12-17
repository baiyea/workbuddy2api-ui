#!/usr/bin/env bash
set -euo pipefail

repo_root="${1:-$(cd "$(dirname "$0")/.." && pwd)}"
case "$repo_root" in
  /*) ;;
  *) echo "repo root must be absolute" >&2; exit 2 ;;
esac
for path in upstream.lock docker-compose.yml docker-compose.build.yaml LICENSE scripts/overlay.py deploy/core.Dockerfile deploy/console.Dockerfile deploy/compose.acceptance.yml deploy/compose.config.yml deploy/default-config.json deploy/acceptance-config.json deploy/acceptance.env deploy/mock_upstream.py; do
  test -e "$repo_root/$path" || { echo "missing $repo_root/$path" >&2; exit 2; }
done

suffix="$(date +%s)-$$"
fresh_project="wb2api-task4-$suffix"
legacy_project="$fresh_project-legacy"
fresh_port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
legacy_port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
projects=("$fresh_project" "$legacy_project")
acceptance_passed=false
core_image="${WB2A_ACCEPTANCE_CORE_IMAGE:-${fresh_project}-core}"
console_image="${WB2A_ACCEPTANCE_CONSOLE_IMAGE:-${fresh_project}-console}"
expected_commit="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["commit"])' "$repo_root/upstream.lock")"
expected_identity="$(python3 "$repo_root/scripts/overlay.py" identity)"
cookie_file="${TMPDIR:-/tmp}/${legacy_project}.cookie"
standalone=""

compose_for() {
  local project="$1" port="$2"
  shift 2
  local base="$repo_root/docker-compose.build.yaml"
  if [[ "${WB2A_ACCEPTANCE_SKIP_BUILD:-}" == "true" ]]; then base="$repo_root/docker-compose.yml"; fi
  local compose_files=(-f "$base")
  WB2A_BIND_ADDRESS=127.0.0.1 \
  WB2A_PORT="$port" \
  WB2A_AUTHS_VOLUME="${project}_auths" \
  WB2A_DATA_VOLUME="${project}_data" \
  WB2A_KEYS_VOLUME="${project}_keys" \
  WB2A_CONFIG_FILE="${WB2A_ACCEPTANCE_CONFIG_FILE:-$repo_root/deploy/default-config.json}" \
  WB2A_ACCEPTANCE_MOCK="$repo_root/deploy/mock_upstream.py" \
  WB2A_ACCEPTANCE_CORE_IMAGE="$core_image" \
  WB2A_ACCEPTANCE_CONSOLE_IMAGE="$console_image" \
  WB2A_ADMIN_KEY="${WB2A_ACCEPTANCE_ADMIN_KEY:-}" \
  WB2A_API_KEY="${WB2A_ACCEPTANCE_API_KEY:-}" \
  WB2A_PUBLIC_ORIGIN="http://127.0.0.1:$port" \
  docker compose --env-file "$repo_root/deploy/acceptance.env" --project-directory "$repo_root" -p "$project" \
    "${compose_files[@]}" -f "$repo_root/deploy/compose.acceptance.yml" "$@"
}

build_images() {
  local project="$1" port="$2"
  if [[ "${WB2A_ACCEPTANCE_SKIP_BUILD:-}" == "true" ]]; then
    docker image inspect "$core_image" "$console_image" | python3 -c '
import json,sys
assert all(i["Os"] == "linux" and i["Architecture"] == "amd64" for i in json.load(sys.stdin))
'
    return
  fi
  local build_http_proxy="${WB2A_BUILD_HTTP_PROXY-${HTTP_PROXY:-}}"
  local build_https_proxy="${WB2A_BUILD_HTTPS_PROXY-${HTTPS_PROXY:-}}"
  local args=(--pull)
  [[ -z "$build_http_proxy" ]] || args+=(--build-arg "HTTP_PROXY=$build_http_proxy")
  [[ -z "$build_https_proxy" ]] || args+=(--build-arg "HTTPS_PROXY=$build_https_proxy")
  compose_for "$project" "$port" build "${args[@]}"
}

# Production smoke only substitutes image refs and an isolated port in a copied file.
standalone_compose() {
  env -u WB2A_ADMIN_KEY -u WB2A_API_KEY \
  docker compose --env-file /dev/null --project-directory "$standalone" -p "$fresh_project" \
    -f "$standalone/docker-compose.yml" "$@"
}

assert_standalone_keys() {
  standalone_compose logs --no-color console | standalone_compose exec -T core python3 -c '
import json,os,sys,urllib.request
logs=sys.stdin.read()
base=json.load(open("/run/wb2a/keys.json"))
admin=os.environ.get("WB2A_ADMIN_KEY") or base["admin_key"]
api=os.environ.get("WB2A_API_KEY") or base["api_key"]
case=sys.argv[1]
assert admin == ("c"*32 if case in ("admin", "both") else base["admin_key"])
assert api == ("fixture-api" if case in ("api", "both") else base["api_key"])
assert len(admin) >= 32 and api and len({admin,api,base["bridge_key"]}) == 3
assert "管理密钥（仅交给管理员）: " + admin in logs
assert api not in logs and base["bridge_key"] not in logs
with urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:7863/status",
        headers={"Authorization":"Bearer " + api}), timeout=5) as response:
    assert response.status == 200
with urllib.request.urlopen(urllib.request.Request("http://console:7863/admin/login",
        data=json.dumps({"key":admin}).encode(),
        headers={"Origin":"http://console:7863","Content-Type":"application/json"}), timeout=5) as response:
    assert response.status == 200
' "${1:-none}"
}

create_volumes() {
  local project="$1"
  for kind in auths data keys; do
    docker volume create --label "wb2a.acceptance=$project" "${project}_${kind}" >/dev/null
  done
}

wait_live() {
  local url="$1"
  for _ in {1..100}; do
    curl --noproxy '*' -fsS "$url" >/dev/null 2>&1 && return
    sleep 0.1
  done
  echo "timed out waiting for $url" >&2
  return 1
}

remove_project_volumes() {
  local project="$1"
  for kind in auths data keys; do
    local volume="${project}_${kind}" label
    label="$(docker volume inspect -f '{{index .Labels "wb2a.acceptance"}}' "$volume" 2>/dev/null || true)"
    [[ "$label" == "$project" ]] && docker volume rm "$volume" >/dev/null || true
  done
}

cleanup() {
  rm -f -- "$cookie_file"
  if [[ -n "$standalone" ]]; then
    standalone_compose down --remove-orphans >/dev/null 2>&1 || true
    if [[ -d "$standalone/runtime" ]]; then
      docker run --rm --network none --user 0:0 --entrypoint /bin/sh \
        --mount "type=bind,src=$standalone/runtime,dst=/cleanup" "$core_image" \
        -ec 'chown -R "$1:$2" /cleanup' sh "$(id -u)" "$(id -g)" >/dev/null 2>&1 || true
    fi
    rm -rf -- "$standalone"
  fi
  if [[ "$acceptance_passed" == "true" && "${WB2A_ACCEPTANCE_KEEP:-}" == "true" ]]; then
    echo "acceptance kept: http://127.0.0.1:$legacy_port/ (project $legacy_project)"
    return
  fi
  compose_for "$fresh_project" "$fresh_port" down --remove-orphans >/dev/null 2>&1 || true
  compose_for "$legacy_project" "$legacy_port" down --remove-orphans >/dev/null 2>&1 || true
  for project in "${projects[@]}"; do
    remove_project_volumes "$project"
  done
}
trap cleanup EXIT

create_volumes "$fresh_project"
build_images "$fresh_project" "$fresh_port"
# Offline contract checks against both shipped native mains and their actual dependencies.
docker run --rm -i --network none --entrypoint python3 "$core_image" -I -S -B -c '
import sys,unittest
sys.path.insert(0,"/app/scripts")
__file__="/app/scripts/test_daily.py"
exec(compile(sys.stdin.read(), __file__, "exec"))
unittest.main(argv=["daily-contract"])
' < "$repo_root/extensions/scripts/test_daily.py"
# Exercise the packaged entrypoint, including failure before the command is run.
docker run --rm --platform linux/amd64 --network none --entrypoint /bin/sh "$core_image" -ec '
  touch /app/data/existing
  chmod 644 /app/data/existing
  chown 0:0 /app/auths /app/data /run/wb2a /app/data/existing
  exec /usr/local/bin/wb2api-entrypoint.sh sh -ec '\''
    test "$(id -u):$(id -g)" = 10001:10001
    test "$$" = 1
    for directory in /app/auths /app/data /run/wb2a; do
      test "$(stat -c %u:%g:%a "$directory")" = 10001:10001:700
      touch "$directory/writable"
    done
    test "$(stat -c %u:%g:%a /app/data/existing)" = 0:0:644
  '\''
'
if docker run --rm --platform linux/amd64 --network none --read-only "$core_image" sh -c 'exit 0'; then
  echo "permission initialization failure did not stop startup" >&2
  exit 1
fi
docker run --rm --platform linux/amd64 --network none --user 10001:10001 "$core_image" sh -ec 'test "$(id -u)" = 10001'
standalone="$(mktemp -d "${TMPDIR:-/tmp}/wb2a-image-smoke.XXXXXX")"
cp "$repo_root/docker-compose.yml" "$standalone/docker-compose.yml"
python3 -c '
import pathlib,re,sys
path=pathlib.Path(sys.argv[1])
text=path.read_text()
for name, image in zip(("core", "webui"), sys.argv[2:4]):
    text,count=re.subn(r"registry\.cn-hangzhou\.aliyuncs\.com/cateyes/go:wb2api-"+name+r"-[0-9]{10}", lambda _: image, text)
    assert count == 1
assert text.count("0.0.0.0:7863:7863") == 1
path.write_text(text.replace("0.0.0.0:7863:7863", "127.0.0.1:"+sys.argv[4]+":7863"))
' "$standalone/docker-compose.yml" "$core_image" "$console_image" "$fresh_port"
standalone_compose up -d --no-build --pull never
wait_live "http://127.0.0.1:$fresh_port/livez"
assert_standalone_keys
test ! -e "$standalone/.env"
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' "http://127.0.0.1:$fresh_port/healthz")" == "503" ]]
standalone_compose exec -T core python3 -c '
import json,os
assert json.load(open("/app/config.json")) == {}
assert not os.listdir("/app/auths")
assert "MIT License" in open("/app/LICENSE").read()
for name in ("LICENSE","NOTICE.md","SOURCE.json","workbuddy_daily.py","workbuddy_intl_daily.py","deps/wheels.json"):
    assert os.path.getsize("/app/third_party/workbuddy_daily/"+name)>0
assert not os.path.exists("/app/scripts/test_daily.py")
for name in ("LICENSE", "NOTICE", "THIRD-PARTY-LICENSES.md", "SOURCE.json"):
    assert open("/app/licenses/relaykit/" + name).read().strip(), name
source=json.load(open("/app/licenses/relaykit/SOURCE.json"))
assert source["commit"] == "0f38a14a5e8e322ea741478b0e49878be3130e1d"
'
standalone_compose exec -T console test -s /app/LICENSE
[[ "$(standalone_compose exec -T core date +%z)" == "+0800" ]]
[[ "$(standalone_compose exec -T console date +%z)" == "+0800" ]]
[[ "$(standalone_compose exec -T core apk --print-arch)" == "x86_64" ]]
[[ "$(standalone_compose exec -T console apk --print-arch)" == "x86_64" ]]
docker inspect "$(standalone_compose ps -q core)" "$(standalone_compose ps -q console)" | python3 -c '
import json,sys
for container in json.load(sys.stdin):
    assert not container["Config"].get("Healthcheck")
    assert "Health" not in container["State"]
    assert all(m["Type"] == "bind" and "/runtime/wb2api/" in m["Source"] for m in container["Mounts"])
'
standalone_compose exec -T --user 10001:10001 core sh -ec 'echo retained > /app/data/bind-smoke.txt'
standalone_compose exec -T core python3 -c '
from pathlib import Path
status = dict(line.split(":", 1) for line in Path("/proc/1/status").read_text().splitlines())
assert status["Uid"].split() == ["10001"] * 4
assert status["Gid"].split() == ["10001"] * 4
assert status["Name"].strip() == "wb2api"
'
bind_keys_digest="$(standalone_compose exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)"
standalone_compose down --remove-orphans
standalone_compose up -d --no-build --pull never
wait_live "http://127.0.0.1:$fresh_port/livez"
assert_standalone_keys
test ! -e "$standalone/.env"
standalone_compose exec -T core grep -qx retained /app/data/bind-smoke.txt
[[ "$bind_keys_digest" == "$(standalone_compose exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)" ]]
cp "$standalone/docker-compose.yml" "$standalone/docker-compose.default.yml"
for key_case in empty admin api both none; do
  python3 -c '
import json,pathlib,sys
directory=pathlib.Path(sys.argv[1])
case=sys.argv[2]
text=(directory / "docker-compose.default.yml").read_text()
values={"empty":{"WB2A_ADMIN_KEY":"", "WB2A_API_KEY":""},
        "admin":{"WB2A_ADMIN_KEY":"c"*32}, "api":{"WB2A_API_KEY":"fixture-api"},
        "both":{"WB2A_ADMIN_KEY":"c"*32,"WB2A_API_KEY":"fixture-api"}, "none":{}}
for key,value in values[case].items():
    text=text.replace("# "+key+": \"\"", key+": "+json.dumps(value))
(directory / "docker-compose.yml").write_text(text)
' "$standalone" "$key_case"
  cp "$standalone/docker-compose.yml" "$standalone/docker-compose.expected.yml"
  standalone_compose up -d --force-recreate --no-build --pull never
  wait_live "http://127.0.0.1:$fresh_port/livez"
  assert_standalone_keys "$key_case"
  cmp "$standalone/docker-compose.expected.yml" "$standalone/docker-compose.yml"
  test ! -e "$standalone/.env"
  [[ "$bind_keys_digest" == "$(standalone_compose exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)" ]]
done
standalone_compose down --remove-orphans
python3 -m unittest discover -s "$repo_root/deploy" -p test_compose.py -v
missing_config="$repo_root/.build/acceptance-missing-$suffix.json"
test ! -e "$missing_config"
for invalid_config in "$missing_config" "$repo_root/deploy" "$repo_root/README.md"; do
  if WB2A_ACCEPTANCE_CONFIG_FILE="$invalid_config" compose_for "$fresh_project" "$fresh_port" run --rm --no-deps core; then
    echo "invalid selected config unexpectedly started" >&2
    exit 1
  fi
done
test ! -e "$missing_config"
compose_for "$fresh_project" "$fresh_port" up -d --wait --no-build
[[ "$(compose_for "$fresh_project" "$fresh_port" port console 7863)" == "127.0.0.1:$fresh_port" ]]
wait_live "http://127.0.0.1:$fresh_port/livez"
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' "http://127.0.0.1:$fresh_port/healthz")" == "503" ]]
[[ "$(compose_for "$fresh_project" "$fresh_port" exec -T --user 10001:10001 core id -u)" == "10001" ]]
[[ "$(compose_for "$fresh_project" "$fresh_port" exec -T console id -u)" == "10001" ]]

mock_id="$(compose_for "$fresh_project" "$fresh_port" ps -q mock)"
core_id="$(compose_for "$fresh_project" "$fresh_port" ps -q core)"
console_id="$(compose_for "$fresh_project" "$fresh_port" ps -q console)"
docker inspect "$mock_id" "$core_id" "$console_id" | python3 -c '
import json,sys
mock,core,console=json.load(sys.stdin)
assert not any((core["HostConfig"]["PortBindings"] or {}).values())
assert not any((mock["HostConfig"]["PortBindings"] or {}).values())
assert set(mock["NetworkSettings"]["Networks"]) == {sys.argv[1] + "_mock"}
assert set(core["NetworkSettings"]["Networks"]) == {sys.argv[1] + "_mock"}
assert set(console["NetworkSettings"]["Networks"]) == {sys.argv[1] + "_mock", sys.argv[1] + "_entry"}
mounts={m["Destination"]:m["RW"] for m in console["Mounts"]}
assert "/app/auths" not in mounts and "/app/data" not in mounts
assert mounts == {"/run/wb2a": False}
configs=[m for m in core["Mounts"] if m["Destination"] == "/app/config.json"]
assert not configs or (configs[0]["RW"] is False and configs[0]["Source"].endswith("/deploy/default-config.json"))
' "$fresh_project"
compose_for "$fresh_project" "$fresh_port" exec -T core sh -eu -c '
  test "$(stat -c %a /run/wb2a)" = 700
  test "$(stat -c %a /run/wb2a/keys.json)" = 600
  key="$(python3 -c "import json; print(json.load(open(\"/run/wb2a/keys.json\"))[\"bridge_key\"])")"
  wget -qO- --header="Authorization: Bearer $key" http://127.0.0.1:7863/internal/v1/info
' | python3 -c '
import json,sys
info=json.load(sys.stdin)
assert info["protocol"] == 1
assert info["upstream_commit"] == sys.argv[1]
assert info["patch_identity"] == sys.argv[2]
' "$expected_commit" "$expected_identity"
fresh_digest="$(compose_for "$fresh_project" "$fresh_port" exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)"
WB2A_ACCEPTANCE_ADMIN_KEY=cccccccccccccccccccccccccccccccc WB2A_ACCEPTANCE_API_KEY=short-override \
  compose_for "$fresh_project" "$fresh_port" up -d --force-recreate --wait --no-build
curl --noproxy '*' -fsS -H "Origin: http://127.0.0.1:$fresh_port" -H 'Content-Type: application/json' \
  --data '{"key":"cccccccccccccccccccccccccccccccc"}' "http://127.0.0.1:$fresh_port/admin/login" >/dev/null
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' -H 'Authorization: Bearer short-override' "http://127.0.0.1:$fresh_port/status")" == "200" ]]
[[ "$fresh_digest" == "$(compose_for "$fresh_project" "$fresh_port" exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)" ]]
compose_for "$fresh_project" "$fresh_port" exec -T --user 10001:10001 core sh -c 'printf "%s\n" mock-account > /app/auths/preserved.txt; printf "%s\n" mock-state > /app/data/preserved.txt'
build_images "$fresh_project" "$fresh_port"
compose_for "$fresh_project" "$fresh_port" up -d --force-recreate --wait --no-build
[[ "$fresh_digest" == "$(compose_for "$fresh_project" "$fresh_port" exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)" ]]
compose_for "$fresh_project" "$fresh_port" exec -T core sh -c 'grep -qx mock-account /app/auths/preserved.txt && grep -qx mock-state /app/data/preserved.txt'
compose_for "$fresh_project" "$fresh_port" down --remove-orphans >/dev/null
remove_project_volumes "$fresh_project"

export WB2A_ACCEPTANCE_CONFIG_FILE="$repo_root/deploy/acceptance-config.json"
create_volumes "$legacy_project"
docker run --rm --network none \
  --mount "type=volume,src=${legacy_project}_auths,dst=/auths" \
  --mount "type=volume,src=${legacy_project}_data,dst=/data" \
  alpine:3.20 sh -eu -c '
    printf "%s\n" '\''{"auth":{"accessToken":"mock-token","refreshToken":"mock-refresh","expiresAt":4102444800,"domain":"www.workbuddy.ai","realm":"global"},"account":{"uid":"mock","enterpriseId":"","nickname":"fixture"}}'\'' > /auths/workbuddy-mock.json
    printf "%s\n" '\''{"accounts":{"mock":{"credits":77,"err_total":4}}}'\'' > /data/state.json
    printf "%s\n" '\''{"admin_key":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","api_key":"legacy-api"}'\'' > /data/console-keys.json
    chmod 600 /auths/workbuddy-mock.json /data/state.json /data/console-keys.json
    chown -R 10001:10001 /auths /data
  '
legacy_before="$(docker run --rm --network none \
  --mount "type=volume,src=${legacy_project}_auths,dst=/auths,readonly" \
  --mount "type=volume,src=${legacy_project}_data,dst=/data,readonly" \
  alpine:3.20 sh -eu -c 'sha256sum /auths/workbuddy-mock.json /data/console-keys.json | cut -d " " -f1')"
compose_for "$legacy_project" "$legacy_port" up -d --wait --no-build
[[ "$(compose_for "$legacy_project" "$legacy_port" port console 7863)" == "127.0.0.1:$legacy_port" ]]
wait_live "http://127.0.0.1:$legacy_port/livez"
# Check the original state before periodic persistence can write request counters.
compose_for "$legacy_project" "$legacy_port" exec -T core python3 -c '
import json
old=json.load(open("/app/data/console-keys.json"))
new=json.load(open("/run/wb2a/keys.json"))
assert old == {"admin_key":"a"*32,"api_key":"legacy-api"}
assert new["admin_key"] == old["admin_key"] and new["api_key"] == old["api_key"]
assert len(new["bridge_key"]) >= 32 and new["bridge_key"] not in old.values()
assert json.load(open("/app/data/state.json"))["accounts"]["mock"] == {"credits":77,"err_total":4}
auth=json.load(open("/app/auths/workbuddy-mock.json"))
assert auth["account"]["uid"] == "mock" and auth["auth"]["realm"] == "global"
'
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' -H 'Authorization: Bearer legacy-api' "http://127.0.0.1:$legacy_port/status")" == "200" ]]
curl --noproxy '*' -fsS -H "Origin: http://127.0.0.1:$legacy_port" -H 'Content-Type: application/json' \
  --data '{"key":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}' "http://127.0.0.1:$legacy_port/admin/login" >/dev/null
curl --noproxy '*' -fsS -H 'Authorization: Bearer legacy-api' "http://127.0.0.1:$legacy_port/v1/models" | python3 -c '
import json,sys
models=json.load(sys.stdin)["data"]
assert any(model["id"] == "global:mock-model" for model in models)
'
mock_stream="$(curl --noproxy '*' -fsSN -H 'Authorization: Bearer legacy-api' -H 'Content-Type: application/json' \
  --data '{"model":"global:mock-model","messages":[{"role":"user","content":"acceptance"}],"stream":true}' \
  "http://127.0.0.1:$legacy_port/v1/chat/completions")"
[[ "$mock_stream" == *"mock-runtime-ok"* && "$mock_stream" == *"data: [DONE]"* ]]
anthropic_body='{"model":"global:mock-model","max_tokens":32,"messages":[{"role":"user","content":"hello"}]}'
curl --noproxy '*' -fsS -H 'x-api-key: legacy-api' -H 'anthropic-version: 2023-06-01' \
  -H 'Content-Type: application/json' --data "$anthropic_body" \
  "http://127.0.0.1:$legacy_port/v1/messages" | python3 -c '
import json,sys
reply=json.load(sys.stdin)
assert reply["type"] == "message" and reply["role"] == "assistant"
assert reply["model"] == "global:mock-model"
assert reply["content"] == [{"type":"text","text":"mock-runtime-ok"}]
assert reply["stop_reason"] == "end_turn"
assert reply["usage"] == {"input_tokens":1,"output_tokens":1}
'
anthropic_stream="$(curl --noproxy '*' -fsSN -H 'x-api-key: legacy-api' -H 'anthropic-version: 2023-06-01' \
  -H 'Content-Type: application/json' \
  --data '{"model":"global:mock-model","max_tokens":32,"messages":[{"role":"user","content":"hello"}],"stream":true}' \
  "http://127.0.0.1:$legacy_port/v1/messages")"
[[ "$anthropic_stream" == *'mock-runtime-ok'* && "$anthropic_stream" == *'event: message_stop'* ]]
[[ "$anthropic_stream" != *'data: [DONE]'* ]]
for error_case in authentication version; do
  test_api=legacy-api
  test_version=2023-06-01
  if [[ "$error_case" == authentication ]]; then test_api=wrong; else test_version=unsupported; fi
  error_response="$(curl --noproxy '*' -sS -w '\n%{http_code}' \
    -H "x-api-key: $test_api" -H "anthropic-version: $test_version" -H 'Content-Type: application/json' \
    --data "$anthropic_body" "http://127.0.0.1:$legacy_port/v1/messages")"
  python3 -c '
import json,sys
body,status=sys.argv[1].rsplit("\n",1)
reply=json.loads(body)
expected=("401","authentication_error") if sys.argv[2] == "authentication" else ("400","invalid_request_error")
assert status == expected[0]
assert reply["type"] == "error" and reply["error"]["type"] == expected[1]
assert isinstance(reply["error"]["message"],str) and reply["error"]["message"]
' "$error_response" "$error_case"
done
admin_messages_body="{\"conversation_id\":\"acceptance-chat-$suffix\",\"request\":$anthropic_body}"
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' \
  -H "Origin: http://127.0.0.1:$legacy_port" -H 'Content-Type: application/json' \
  --data "$admin_messages_body" "http://127.0.0.1:$legacy_port/admin/messages")" == 401 ]]
curl --noproxy '*' -fsS -H 'Authorization: Bearer legacy-api' "http://127.0.0.1:$legacy_port/status" | python3 -c '
import json,sys
status=json.load(sys.stdin)
assert status["total"] == 1
assert len(status["accounts"]) == 1
account=status["accounts"][0]
assert account["uid"] == "mock" and account["realm"] == "global"
assert account["credits"] == 77
assert account["err_total"] == 4
'
login_json="$(curl --noproxy '*' -fsS -c "$cookie_file" -H "Origin: http://127.0.0.1:$legacy_port" -H 'Content-Type: application/json' \
  --data '{"key":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}' "http://127.0.0.1:$legacy_port/admin/login")"
csrf="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["csrf"])' "$login_json")"
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' -b "$cookie_file" \
  -H "Origin: http://127.0.0.1:$legacy_port" -H 'Content-Type: application/json' \
  --data "$admin_messages_body" "http://127.0.0.1:$legacy_port/admin/messages")" == 403 ]]
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' -b "$cookie_file" \
  -H 'Origin: https://invalid.example' -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' \
  --data "$admin_messages_body" "http://127.0.0.1:$legacy_port/admin/messages")" == 403 ]]
curl --noproxy '*' -fsS -b "$cookie_file" -H "Origin: http://127.0.0.1:$legacy_port" \
  -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' \
  --data "$admin_messages_body" "http://127.0.0.1:$legacy_port/admin/messages" | python3 -c '
import json,sys
reply=json.load(sys.stdin)
assert reply["type"] == "message" and reply["stop_reason"] == "end_turn"
assert reply["content"] == [{"type":"text","text":"mock-runtime-ok"}]
assert reply["usage"] == {"input_tokens":1,"output_tokens":1}
'
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/tasks" | python3 -c '
import json,sys
body=json.load(sys.stdin)
task,=body["items"]
assert task["id"]=="workbuddy_daily" and task["enabled"] is False and body["active_run"] is None
assert task["times"]==["07:17","12:17","23:37"] and task["next_at"] is None
'
[[ "$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' -b "$cookie_file" \
  -H "Origin: http://127.0.0.1:$legacy_port" -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' \
  --data '{"request_id":"disabled-task-acceptance"}' "http://127.0.0.1:$legacy_port/admin/tasks/workbuddy_daily/runs")" == "409" ]]
# Install the offline transport only in this isolated data volume.
compose_for "$legacy_project" "$legacy_port" exec -T core sh -ec 'cat > /app/data/test_daily.py' < "$repo_root/extensions/scripts/test_daily.py"
compose_for "$legacy_project" "$legacy_port" exec -T core sh -ec 'tr -d "\r" > /app/data/mock_daily.py; chmod 755 /app/data/mock_daily.py' < "$repo_root/deploy/mock_daily.py"
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/tasks/snapshot" | python3 -c '
import json,sys
a=json.load(sys.stdin)["accounts"][0]
assert not a.get("steps") and a["reward"] is None
assert any(t["id"]=="growth:first_chat" and t["status"]=="claimed" and t["reward"] is None for t in a["tasks"])
'
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/tasks" | python3 -c '
import json,sys
d=json.load(sys.stdin)
assert not d["items"][0]["enabled"] and not d["active_run"]
assert all(r["task_id"]!="workbuddy_daily" for r in d["latest_runs"])
'

curl --noproxy '*' -fsS -b "$cookie_file" -H "Origin: http://127.0.0.1:$legacy_port" \
  -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' --data '{"enabled":true}' \
  "http://127.0.0.1:$legacy_port/admin/tasks/workbuddy_daily/enabled" | python3 -c 'import sys,json;assert json.load(sys.stdin)["enabled"] is True'
request_id="acceptance-run-$suffix"
run_json="$(curl --noproxy '*' -fsS -b "$cookie_file" -H "Origin: http://127.0.0.1:$legacy_port" \
  -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' --data "{\"request_id\":\"$request_id\"}" \
  "http://127.0.0.1:$legacy_port/admin/tasks/workbuddy_daily/runs")"
run_id="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["id"])' "$run_json")"
for _ in {1..100}; do
  run_json="$(curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/task-runs/$run_id")"
  python3 -c 'import json,sys; raise SystemExit(json.loads(sys.argv[1])["finished_at"] is None)' "$run_json" && break
  sleep 0.1
done
python3 -c '
import json,sys
run=json.loads(sys.argv[1])
assert run["status"] == "success" and run["request_id"] == sys.argv[2]
a,=run["accounts"]
assert a["uid"]=="mock" and a["status"]=="success" and a["detail"]=="daily_complete"
assert a["reward"]==12 and a["before"]["value"]==a["after"]["value"]==0 and a["done"]==a["total"]==1
assert {"name":"每日签到","status":"called"} in a["steps"]
items={row["id"]:row for row in a["tasks"]}
assert items["sign"]["reward"]==12
assert items["growth:first_chat"]["status"]=="claimed" and items["growth:first_chat"]["reward"] is None
assert "mock-token" not in sys.argv[1] and "mock-refresh" not in sys.argv[1]
' "$run_json" "$request_id"
legacy_key_digest="$(compose_for "$legacy_project" "$legacy_port" exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)"
compose_for "$legacy_project" "$legacy_port" up -d --force-recreate --wait --no-build
[[ "$legacy_key_digest" == "$(compose_for "$legacy_project" "$legacy_port" exec -T core sha256sum /run/wb2a/keys.json | cut -d' ' -f1)" ]]
login_json="$(curl --noproxy '*' -fsS -c "$cookie_file" -H "Origin: http://127.0.0.1:$legacy_port" -H 'Content-Type: application/json' \
  --data '{"key":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}' "http://127.0.0.1:$legacy_port/admin/login")"
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/task-runs/$run_id" | python3 -c '
import json,sys
run=json.load(sys.stdin)
assert run == json.loads(sys.argv[1]) and run["finished_at"] is not None
' "$run_json"
run_day="$(python3 -c '
from datetime import datetime, timedelta, timezone
import json,sys
start=datetime.fromisoformat(json.loads(sys.argv[1])["started_at"].replace("Z","+00:00"))
print(start.astimezone(timezone(timedelta(hours=8))).date())
' "$run_json")"
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/tasks/snapshot" | python3 -c '
import json,sys
a,=json.load(sys.stdin)["accounts"]
assert a["uid"]=="mock" and a["tasks"] and not a.get("steps") and a["reward"] is None
'
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/tasks/day?date=$run_day" | python3 -c '
import json,sys
day=json.load(sys.stdin)
assert day["date"]==sys.argv[2] and "mock" in day["uids"]
run,=[r for r in day["items"] if r["task_id"]=="workbuddy_daily"]
assert run==dict(json.loads(sys.argv[1]), log="")
' "$run_json" "$run_day"
curl --noproxy '*' -fsS -b "$cookie_file" "http://127.0.0.1:$legacy_port/admin/tasks" | python3 -c '
import json,sys
task,=json.load(sys.stdin)["items"]
assert task["enabled"] and task["next_at"]
'
legacy_after="$(compose_for "$legacy_project" "$legacy_port" exec -T core sh -eu -c \
  'sha256sum /app/auths/workbuddy-mock.json /app/data/console-keys.json | cut -d " " -f1')"
[[ "$legacy_before" == "$legacy_after" ]]
# Requests update pool metrics; preserve credentials byte-for-byte and state semantics.
compose_for "$legacy_project" "$legacy_port" exec -T core python3 -c '
import datetime,json
state=json.load(open("/app/data/state.json"))
assert set(state["accounts"]) == {"mock"}
account=state["accounts"]["mock"]
assert account["credits"] == 77 and account["err_total"] == 4
assert account["success_count"] == 4
assert datetime.datetime.fromisoformat(account["last_success"]).year > 1
'

for sdk in "${WB2A_SDK_PYTHON:-}" "${WB2A_SDK_PYTHON_V2:-}"; do
  [[ -n "$sdk" ]] || continue
  "$sdk" "$repo_root/scripts/check_anthropic_sdk.py" \
    --url "http://127.0.0.1:$legacy_port" --key legacy-api --model global:mock-model
done
if [[ -n "${WB2A_SDK_NODE_MODULES:-}" ]]; then
  NODE_PATH="$WB2A_SDK_NODE_MODULES" node "$repo_root/scripts/check_anthropic_sdk.cjs" "$legacy_port"
fi
if [[ -n "${WB2A_RESPONSES_SDK_PYTHON:-}" ]]; then
  "$WB2A_RESPONSES_SDK_PYTHON" "$repo_root/scripts/check_responses_sdk.py" \
    --url "http://127.0.0.1:$legacy_port" --key legacy-api --model global:mock-model
fi
compose_for "$legacy_project" "$legacy_port" exec -T core python3 - "http://127.0.0.1:$legacy_port" \
  "${WB2A_SDK_PYTHON:+claude-legacy}" "${WB2A_SDK_PYTHON_V2:+claude-v2}" \
  "${WB2A_RESPONSES_SDK_PYTHON:+responses}" \
  < "$repo_root/scripts/check_protocol_gateway.py"

acceptance_passed=true
echo "acceptance passed: fresh/rebuild/legacy; isolated mock URL http://127.0.0.1:$legacy_port/"
