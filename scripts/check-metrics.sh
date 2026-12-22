#!/usr/bin/env bash
# Run from the repository root on an isolated development host.
set -euo pipefail
work=$(mktemp -d)
pid=
cleanup() {
  if [[ -n "$pid" ]]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" || true
  fi
  rm -f "$work"/{server,stock.db,stock.db-shm,stock.db-wal,public,metrics}
  rmdir "$work"
}
trap cleanup EXIT
go build -o "$work/server" ./cmd/server
cd "$work"
env -i KARTG_ENV=production JWT_SECRET="$(openssl rand -hex 32)" \
  ADMIN_PASSWORD="$(openssl rand -hex 16)" DB_PATH=stock.db \
  HTTP_PORT=18080 GRPC_PORT=15051 METRICS_ADDR=127.0.0.1:19090 ./server &
pid=$!
curl --noproxy '*' -fs --retry 5 --retry-connrefused http://127.0.0.1:18080/livez >/dev/null
kill -0 "$pid"
code=$(curl --noproxy '*' -sS -o public -w '%{http_code}' http://127.0.0.1:18080/metrics)
[[ "$code" == 404 ]]
code=$(curl --noproxy '*' -sS -o metrics -w '%{http_code}' http://127.0.0.1:19090/metrics)
[[ "$code" == 200 ]]
for name in go_goroutines go_sql_open_connections kartg_cartridge_total kartg_http_requests_total grpc_server_started_total; do
  grep -m1 "^$name[ {]" metrics
done
