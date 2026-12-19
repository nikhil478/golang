# Production debugging exercise: pool starvation

## Incident brief

A small number of long-running operations can occupy every connection in a process pool. Short requests then wait to acquire a connection even when PostgreSQL is not CPU-bound. Unlike broad pool exhaustion from high request volume, pool starvation is caused by a few operations holding connections much longer than normal.

The local `/api/v1/simulate/long-transaction` route holds its transaction and connection for 10 seconds. The lab reduces each API instance's pool to one connection, so two long transactions can occupy the two application pools.

## Start with a small pool

From the repository root, stop the stack without deleting its database volume, then restart with one connection per API instance:

```bash
docker compose -f practice/db/docker-compose.yml down
DB_POOL_MAX_CONNS=1 DB_POOL_MIN_CONNS=1 \
  docker compose -f practice/db/docker-compose.yml up --build
```

For an existing database volume, apply the long-transaction guard-row migration if it has not already been applied:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/017_create_long_transaction_lab.sql
```

## Occupy the pools with a few long operations

In one terminal, start two long-transaction requests concurrently and leave them running:

```bash
for i in 1 2; do
  curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
    http://localhost:8080/api/v1/simulate/long-transaction &
done
wait
```

Nginx distributes requests across both API instances. Check the per-instance acquired connection counts in Prometheus:

```promql
db_pool_acquired_connections
```

Each pool has a maximum of one connection. If both requests are not occupying separate instances, repeat one request while watching the per-instance metrics. The second transaction may be waiting on the first transaction's guard-row lock; it still holds its own pool connection while waiting.

While the long transactions are running, call a short query from another terminal:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/stale-connection
```

The short request can wait for a connection even though its `SELECT 1` is quick. The `/health` endpoint does not use PostgreSQL and should remain fast, helping distinguish pool wait from general API unavailability.

## Confirm the cause

Inspect transaction states and lock waits:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, state, wait_event_type, wait_event,
           pg_blocking_pids(pid) AS blocking_pids,
           now() - xact_start AS transaction_age,
           left(query, 100) AS query
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
    ORDER BY xact_start NULLS LAST;"
```

Compare acquired and maximum pool connections:

```promql
db_pool_acquired_connections / db_pool_max_connections
```

Compare request latency for the long and short routes:

```promql
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route=~"GET /api/v1/simulate/(long-transaction|stale-connection)"
    }[1m])
  )
)
```

The pool's acquired count reaching its maximum while short requests slow down indicates acquisition queueing. Long transaction ages and lock waits identify the connection holders. Requests waiting in the Go pool do not yet have PostgreSQL sessions, so they will not appear in `pg_stat_activity`.

## Investigate and mitigate

Find the code paths keeping connections or transactions open, especially while waiting on locks, remote calls, or application-side work. Reduce transaction scope and duration first; propagate request cancellation and set appropriate lock/statement timeouts. Avoid treating a larger pool as the default fix, because it may transfer the queue to PostgreSQL and increase contention.

Record which operations held connections, per-instance acquired/max counts, short-request latency, transaction ages, lock waits, and the safest remediation to validate under representative load.
