#!/usr/bin/env bash
# Изолированный synthetic smoke: отдельный disposable контейнер без сети.
set -euo pipefail
repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
container="itmap-worker-smoke-$$"
tmp_dir="$(mktemp -d)"
worker_pid=""
cleanup() {
  if [[ -n "$worker_pid" ]]; then kill "$worker_pid" 2>/dev/null || true; wait "$worker_pid" 2>/dev/null || true; fi
  docker rm -f "$container" >/dev/null 2>&1 || true
  rm -rf "$tmp_dir"
}
trap cleanup EXIT

cd "$repo_dir"
CGO_ENABLED=0 go build -tags mariadb -o "$tmp_dir/itmap-worker" ./cmd/itmap-worker
CGO_ENABLED=0 go build -tags mariadb -o "$tmp_dir/itmap-recovery" ./cmd/itmap-recovery
CGO_ENABLED=0 go build -tags mariadb -o "$tmp_dir/itmap-schema-audit" ./cmd/itmap-schema-audit
chmod 755 "$tmp_dir/itmap-worker"
docker run -d --name "$container" --network none \
  -e MARIADB_ROOT_PASSWORD=ci_only_disposable_root \
  -e MARIADB_DATABASE=itmap_worker_staging \
  -e MARIADB_USER=itmap_worker_app \
  -e MARIADB_PASSWORD=ci_only_disposable_worker mariadb:10.11 >/dev/null
[[ "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$container")" == none ]]
ready=0
for _ in $(seq 1 60); do
  # Entrypoint starts a temporary socket-only server during initialization.
  # Wait for the final TCP listener and the application account instead.
  if docker exec "$container" mariadb --protocol=tcp -h 127.0.0.1 -u itmap_worker_app -pci_only_disposable_worker itmap_worker_staging --skip-column-names -e "SELECT 1" >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
[[ "$ready" == 1 ]] || { echo 'synthetic MariaDB did not start' >&2; exit 1; }
docker exec -i "$container" mariadb -u root -pci_only_disposable_root itmap_worker_staging < "$repo_dir/db/testdata/empty-schema.sql"
docker exec "$container" mariadb -u root -pci_only_disposable_root itmap_worker_staging -e \
  "INSERT INTO app_runtime_generation(id,generation) VALUES(1,'11111111-2222-4333-8444-555555555555'); INSERT INTO firecrawl_settings(id,scheduler_json) VALUES(1,'{\"enabled\":false,\"ownerName\":\"CI_OWNER\"}');"
docker cp "$tmp_dir/itmap-worker" "$container:/tmp/itmap-worker"
docker cp "$tmp_dir/itmap-recovery" "$container:/tmp/itmap-recovery"
run_recovery() {
  docker exec --user mysql -e ITMAP_RECOVERY_ENABLED=1 \
    -e DB_HOST=127.0.0.1 -e DB_PORT=3306 -e DB_NAME=itmap_worker_staging \
    -e DB_USER=itmap_worker_app -e DB_PASSWORD=ci_only_disposable_worker \
    -e SESSION_SECRET=ci_only_synthetic_session_secret_32_characters \
    "$container" /tmp/itmap-recovery "$@"
}
[[ "$(run_recovery inspect)" == 'confirmed=0 blocked=0 commit_unknown=0' ]] || { echo 'empty recovery inspection failed' >&2; exit 1; }
if run_recovery apply >"$tmp_dir/recovery-guard"; then echo 'recovery apply bypassed explicit guard' >&2; exit 1; fi
[[ "$(cat "$tmp_dir/recovery-guard")" == recovery_apply_not_enabled ]] || { echo 'unexpected recovery guard result' >&2; exit 1; }
docker cp "$tmp_dir/itmap-schema-audit" "$container:/tmp/itmap-schema-audit"
run_schema_audit() {
  docker exec --user mysql -e ITMAP_SCHEMA_AUDIT=1 \
    -e DB_HOST=127.0.0.1 -e DB_PORT=3306 -e DB_NAME=itmap_worker_staging \
    -e DB_USER=itmap_worker_app -e DB_PASSWORD=ci_only_disposable_worker \
    "$container" /tmp/itmap-schema-audit
}
[[ "$(run_schema_audit)" == schema_audit_compatible ]] || { echo 'baseline audit failed' >&2; exit 1; }
docker exec "$container" mariadb -u root -pci_only_disposable_root itmap_worker_staging -e 'CREATE TABLE ci_unexpected_schema_object (id INT PRIMARY KEY)'
if run_schema_audit >"$tmp_dir/audit-result"; then echo 'audit accepted extra table' >&2; exit 1; fi
[[ "$(cat "$tmp_dir/audit-result")" == schema_audit_mismatch_or_incomplete ]] || { echo 'audit failure not classified' >&2; exit 1; }
docker exec "$container" mariadb -u root -pci_only_disposable_root itmap_worker_staging -e 'DROP TABLE ci_unexpected_schema_object'
[[ "$(run_schema_audit)" == schema_audit_compatible ]] || { echo 'audit did not recover after fixture removal' >&2; exit 1; }

start_worker() {
  local log_file="$1"
  docker exec --user mysql \
    -e APP_ENV=staging -e DB_HOST=127.0.0.1 -e DB_PORT=3306 \
    -e DB_NAME=itmap_worker_staging -e DB_USER=itmap_worker_app \
    -e DB_PASSWORD=ci_only_disposable_worker \
    -e SESSION_SECRET=ci_only_synthetic_session_secret_32_characters \
    -e ITMAP_WORKER_ENABLED=1 -e ITMAP_PARSER_EXECUTION_ENABLED=1 \
    -e ITMAP_WORKER_STAGING_REAL_PROVIDERS=1 -e ITMAP_WORKER_HEALTH_ENABLED=1 \
    "$container" sh -c 'echo $$ > /tmp/itmap-worker-smoke.pid; exec /tmp/itmap-worker' >"$log_file" 2>&1 &
  worker_pid=$!
}
http_get() {
  timeout 3s docker exec "$container" bash -c 'exec 3<>/dev/tcp/127.0.0.1/18082; printf "GET %s HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" "$1" >&3; cat <&3' _ "$1" 2>/dev/null
}
wait_live() {
  for _ in $(seq 1 30); do
    if http_get /healthz | grep -q '"live":true'; then return 0; fi
    if ! kill -0 "$worker_pid" 2>/dev/null; then return 1; fi
    sleep 1
  done
  return 1
}

start_worker "$tmp_dir/term.log"
wait_live || { echo 'worker did not become live' >&2; cat "$tmp_dir/term.log" >&2; exit 1; }
http_get /readyz | grep -q 'HTTP/1.1 503' || { echo 'disabled scheduler reported ready' >&2; exit 1; }
# Сборщик стартует сам, при закрытой админке и выключенном парсинге.
sampled=0
for _ in $(seq 1 15); do
  samples="$(docker exec "$container" mariadb -u root -pci_only_disposable_root --skip-column-names --batch itmap_worker_staging -e "SELECT COUNT(*) FROM parser_error_daily WHERE owner_name='CI_OWNER' AND p1_peak=0 AND p2_peak=0 AND first_sample_at>0 AND last_sample_at>=first_sample_at")"
  if [[ "$samples" == 1 ]]; then sampled=1; break; fi
  sleep 1
done
[[ "$sampled" == 1 ]] || { echo 'standalone worker did not record P1/P2' >&2; exit 1; }
# A second instance cannot bind the diagnostic socket. It must exit before
# entering the engine, without disturbing the first process or leaking secrets.
if timeout 30s docker exec --user mysql \
    -e APP_ENV=staging -e DB_HOST=127.0.0.1 -e DB_PORT=3306 \
    -e DB_NAME=itmap_worker_staging -e DB_USER=itmap_worker_app \
    -e DB_PASSWORD=ci_only_disposable_worker \
    -e SESSION_SECRET=ci_only_synthetic_session_secret_32_characters \
    -e ITMAP_WORKER_ENABLED=1 -e ITMAP_PARSER_EXECUTION_ENABLED=1 \
    -e ITMAP_WORKER_STAGING_REAL_PROVIDERS=1 -e ITMAP_WORKER_HEALTH_ENABLED=1 \
    "$container" /tmp/itmap-worker >"$tmp_dir/collision.log" 2>&1; then
  echo 'second worker unexpectedly started on occupied diagnostics port' >&2; exit 1
else
  collision_status=$?
  [[ "$collision_status" != 124 ]] || { echo 'second worker did not exit' >&2; exit 1; }
fi
grep -q 'startup_or_runtime_failure' "$tmp_dir/collision.log" || { echo 'collision exit reason missing' >&2; exit 1; }
if grep -E 'ci_only_disposable_worker|ci_only_synthetic_session_secret' "$tmp_dir/collision.log" >/dev/null; then
  echo 'collision log exposed credentials' >&2; exit 1
fi
http_get /healthz | grep -q '"live":true' || { echo 'first worker stopped after collision' >&2; exit 1; }
counts="$(docker exec "$container" mariadb -u root -pci_only_disposable_root --skip-column-names --batch itmap_worker_staging -e 'SELECT (SELECT COUNT(*) FROM apify_runs)+(SELECT COUNT(*) FROM scheduler_attempts)+(SELECT COUNT(*) FROM scheduler_jobs)')"
[[ "$counts" == 0 ]] || { echo 'bind collision unexpectedly created work' >&2; exit 1; }
docker exec "$container" sh -c 'kill -TERM "$(cat /tmp/itmap-worker-smoke.pid)"'
for _ in $(seq 1 30); do
  if ! kill -0 "$worker_pid" 2>/dev/null; then break; fi
  sleep 1
done
if kill -0 "$worker_pid" 2>/dev/null; then echo 'worker did not stop on SIGTERM' >&2; exit 1; fi
if ! wait "$worker_pid"; then echo 'worker did not stop cleanly' >&2; exit 1; fi
worker_pid=""

start_worker "$tmp_dir/generation.log"
wait_live || { echo 'restarted worker did not become live' >&2; cat "$tmp_dir/generation.log" >&2; exit 1; }
docker exec "$container" mariadb -u root -pci_only_disposable_root itmap_worker_staging -e \
  "UPDATE app_runtime_generation SET generation='22222222-2222-4333-8444-555555555555' WHERE id=1"
for _ in $(seq 1 25); do
  if ! kill -0 "$worker_pid" 2>/dev/null; then break; fi
  sleep 1
done
if kill -0 "$worker_pid" 2>/dev/null; then echo 'worker did not stop on generation change' >&2; exit 1; fi
if wait "$worker_pid"; then echo 'generation change returned success' >&2; exit 1; fi
worker_pid=""
grep -q 'generation_changed' "$tmp_dir/generation.log" || { echo 'generation exit reason missing' >&2; exit 1; }
counts="$(docker exec "$container" mariadb -u root -pci_only_disposable_root --skip-column-names --batch itmap_worker_staging -e 'SELECT (SELECT COUNT(*) FROM apify_runs)+(SELECT COUNT(*) FROM scheduler_attempts)+(SELECT COUNT(*) FROM scheduler_jobs)')"
[[ "$counts" == 0 ]] || { echo 'isolated smoke unexpectedly created work' >&2; exit 1; }
# Exercise production configuration against the same isolated, empty DB only.
# Scheduler remains disabled, so the process must not create paid work.
docker exec "$container" sh -ec '
  install -d -m 0755 /opt/itmap/worker /opt/itmap/worker/previous /opt/itmap/worker/candidate
  install -d -m 0700 -o mysql -g mysql /run/itmap-worker
  install -m 0755 /tmp/itmap-worker /opt/itmap/worker/previous/itmap-worker
  install -m 0755 /tmp/itmap-worker /opt/itmap/worker/candidate/itmap-worker
'

start_release_worker() {
  local release="$1"
  docker exec --user mysql \
    -e APP_ENV=production -e DB_HOST=127.0.0.1 -e DB_PORT=3306 \
    -e DB_NAME=itmap_worker_staging -e DB_USER=itmap_worker_app \
    -e DB_PASSWORD=ci_only_disposable_worker \
    -e SESSION_SECRET=ci_only_synthetic_session_secret_32_characters \
    -e ITMAP_WORKER_ENABLED=1 -e ITMAP_PARSER_EXECUTION_ENABLED=1 \
    -e ITMAP_WORKER_PRODUCTION_ENABLED=1 -e ITMAP_WORKER_HEALTH_ENABLED=1 \
    -e ITMAP_WORKER_RELEASE_CONTROL_ENABLED=1 \
    "$container" sh -c 'echo $$ > /tmp/itmap-worker-smoke.pid; exec "$1"' _ \
    "/opt/itmap/worker/$release/itmap-worker" >"$tmp_dir/$release.log" 2>&1 &
  worker_pid=$!
}

release_request() {
  local endpoint="$1" body="${2:-}"
  if [[ -z "$body" ]]; then
    printf 'GET /%s HTTP/1.0\r\nHost: localhost\r\n\r\n' "$endpoint"
  else
    printf 'POST /%s HTTP/1.0\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: %s\r\n\r\n%s' "$endpoint" "${#body}" "$body"
  fi | timeout 5s docker exec -i "$container" socat STDIO,ignoreeof UNIX-CONNECT:/run/itmap-worker/release.sock |
    python3 -c 'import json, sys; header, body = sys.stdin.buffer.read().split(b"\r\n\r\n", 1); assert header.split()[1] == b"200", (sys.argv[1], header.splitlines()[0]); print(json.dumps(json.loads(body), sort_keys=True))' "$endpoint"
}

instance_nonce() {
  local release="$1" paused="$2" info
  info="$(release_request instance)"
  local pid
  pid="$(docker exec "$container" cat /tmp/itmap-worker-smoke.pid)"
  [[ "$(docker exec --user mysql "$container" readlink "/proc/$pid/exe")" == "/opt/itmap/worker/$release/itmap-worker" ]] || return 1
  python3 -c 'import json, sys; data = json.loads(sys.argv[1]); assert data["pid"] == int(sys.argv[2]) and data["paused"] == json.loads(sys.argv[3]), (data["pid"], sys.argv[2], data["paused"], sys.argv[3]); print(data["instance"])' "$info" "$pid" "$paused"
}

stop_release_worker() {
  docker exec "$container" sh -c 'kill -TERM "$(cat /tmp/itmap-worker-smoke.pid)"'
  for _ in $(seq 1 30); do
    if ! kill -0 "$worker_pid" 2>/dev/null; then break; fi
    sleep 1
  done
  if kill -0 "$worker_pid" 2>/dev/null; then echo 'release worker did not stop on SIGTERM' >&2; return 1; fi
  wait "$worker_pid"
  worker_pid=""
}

start_release_worker previous
wait_live || { echo 'production configuration did not become live on disposable DB' >&2; cat "$tmp_dir/previous.log" >&2; exit 1; }
http_get /readyz | grep -q 'HTTP/1.1 503' || { echo 'disabled scheduler reported ready in production configuration' >&2; exit 1; }
previous_nonce="$(instance_nonce previous false)"
ledger="$(release_request ledger)"
token=ci_joint_rollback
docker exec "$container" sh -ec 'umask 022; printf "%s\n" "$1" > /opt/itmap/worker/release-hold' _ "$token"
release_request pause "{\"instance\":\"$previous_nonce\",\"token\":\"$token\"}" | grep -q '"state": "held"'
stop_release_worker

start_release_worker candidate
wait_live || { echo 'candidate worker did not become live' >&2; exit 1; }
candidate_nonce="$(instance_nonce candidate true)"
[[ "$candidate_nonce" != "$previous_nonce" ]]
[[ "$(release_request ledger)" == "$ledger" ]]
stop_release_worker

start_release_worker previous
wait_live || { echo 'restored worker did not become live' >&2; exit 1; }
restored_nonce="$(instance_nonce previous true)"
[[ "$restored_nonce" != "$candidate_nonce" && "$restored_nonce" != "$previous_nonce" ]]
docker exec "$container" rm /opt/itmap/worker/release-hold
release_request resume "{\"instance\":\"$restored_nonce\",\"token\":\"$token\"}" | grep -q '"state": "resumed"'
[[ "$(instance_nonce previous false)" == "$restored_nonce" ]]
[[ "$(release_request ledger)" == "$ledger" ]]
stop_release_worker
counts="$(docker exec "$container" mariadb -u root -pci_only_disposable_root --skip-column-names --batch itmap_worker_staging -e 'SELECT (SELECT COUNT(*) FROM apify_runs)+(SELECT COUNT(*) FROM scheduler_attempts)+(SELECT COUNT(*) FROM scheduler_jobs)')"
[[ "$counts" == 0 ]] || { echo 'production configuration unexpectedly created work' >&2; exit 1; }
echo 'PASS: isolated worker lifecycle; no network or paid operations'

start_release_worker candidate
wait_live
disposition_sql() {
  docker exec -i "$container" mariadb -u root -pci_only_disposable_root --batch --skip-column-names itmap_worker_staging "$@"
}
unresolved() {
  http_get /recoveryz | tail -1 | python3 -c 'import json,sys; print(json.load(sys.stdin)["actorCurrentUnresolved"])'
}
record_disposition() {
  docker exec --user mysql -e ITMAP_RECOVERY_ENABLED=1 -e ITMAP_RECOVERY_APPLY=1 \
    -e ITMAP_RECOVERY_QUIESCED=1 \
    -e DB_HOST=127.0.0.1 -e DB_PORT=3306 -e DB_NAME=itmap_worker_staging \
    -e DB_USER=itmap_worker_app -e DB_PASSWORD=ci_only_disposable_worker \
    "$container" /tmp/itmap-recovery "$@"
}
target=00000000000000000000000000000001
other=00000000000000000000000000000002
disposition_sql <<'SQL'
INSERT INTO apify_runs (id,generation,operation_key,profile,account_id,key_hash,period_start,period_end,reserved_usd,state,error_code,created_at,updated_at)
VALUES ('00000000000000000000000000000001','22222222-2222-4333-8444-555555555555',CONCAT('go398:',REPEAT('a',64)),'free','CIAccount','CIkey','CIstart','CIend',0.25,'uncertain','apify_uncertain',1,1),
       ('00000000000000000000000000000002','22222222-2222-4333-8444-555555555555',CONCAT('go398:',REPEAT('b',64)),'free','CIAccount','CIkey','CIstart','CIend',0.25,'starting','',1,1);
SQL
[[ "$(unresolved)" == 2 ]]
disposition_sql < "$repo_dir/db/migrations/2027-01-02-apify-recovery-dispositions.sql"
[[ "$(unresolved)" == 2 ]]
disposition_before="$(release_request ledger)"
if run_recovery abandon "$target" CI-APPROVAL; then exit 1; fi
if record_disposition abandon "$other" CI-APPROVAL; then exit 1; fi
[[ "$(record_disposition abandon "$target" CI-APPROVAL)" == recovery_disposition_recorded ]]
if record_disposition abandon "$target" CI-DUPLICATE; then exit 1; fi
[[ "$(unresolved)" == 1 ]]
[[ "$(release_request ledger)" != "$disposition_before" ]]
[[ "$(disposition_sql -e "SELECT COUNT(*) FROM apify_runs WHERE id='$target' AND state='uncertain' AND run_id='' AND dataset_id='' AND charged_usd IS NULL AND reserved_usd=0.25 AND error_code='apify_uncertain' AND operation_key=CONCAT('go398:',REPEAT('a',64)) AND created_at=1 AND updated_at=1")" == 1 ]]
disposition_sql -e "UPDATE apify_runs SET updated_at=2 WHERE id='$target'"
[[ "$(unresolved)" == 2 ]]
disposition_sql -e "UPDATE apify_runs SET updated_at=1 WHERE id='$target'"
[[ "$(record_disposition reopen "$target" CI-ROLLBACK)" == recovery_disposition_recorded ]]
[[ "$(unresolved)" == 2 ]]
[[ "$(disposition_sql -e "SELECT GROUP_CONCAT(action ORDER BY event_id) FROM apify_recovery_dispositions WHERE operation_id='$target' AND operator<>'' AND recorded_at IS NOT NULL")" == abandon,reopen ]]
echo 'PASS: addressable recovery disposition, audit trail and rollback through CLI and worker diagnostics'
