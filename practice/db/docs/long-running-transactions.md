# Production debugging exercise: long-running transactions

## Incident brief

An application starts a transaction, locks a row, then performs application-side work before committing. While the request is waiting, the transaction keeps its database connection and row lock. PostgreSQL reports the session as `idle in transaction`, and competing updates or locks can be blocked even though no SQL is currently executing.

The local route `GET /api/v1/simulate/long-transaction` locks a dedicated guard row and deliberately waits for 10 seconds before committing. This demonstrates a transaction that remains open while the application is idle. The fixture is isolated from the normal `tasks` data.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the guard-row migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/017_create_long_transaction_lab.sql
```

The migration creates one dedicated row and does not modify other database data.

## Observe the long transaction

In one terminal, call the route:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/long-transaction
```

While the request is waiting, inspect the API session in another terminal:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, state, now() - xact_start AS transaction_age,
           wait_event_type, wait_event, left(query, 120) AS last_query
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
      AND xact_start IS NOT NULL
    ORDER BY xact_start;"
```

During the application-side wait, the session should show `idle in transaction`; the transaction age increases while the request is still in progress. The session holds a pool connection and the guard-row lock for up to 10 seconds.

## Observe lock contention

While the API request is still running, try to acquire the same row lock from a separate session:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    BEGIN;
    SELECT id
    FROM long_transaction_lab_guard
    WHERE id = 1
    FOR UPDATE;
    COMMIT;"
```

This statement waits for the API transaction to commit. While it waits, inspect blocking relationships:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, state, wait_event_type, wait_event,
           pg_blocking_pids(pid) AS blocking_pids,
           left(query, 120) AS query
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND (state = 'active' OR state = 'idle in transaction');"
```

Use only this dedicated guard row for the exercise. Do not terminate the local database or use application tables to reproduce the lock.

## Observe pool and request metrics

In Prometheus at `http://localhost:9090`, compare the acquired connection count per API instance during the transaction:

```promql
db_pool_acquired_connections
```

Compare transaction database-call p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="long_transaction_simulation"
    }[1m])
  )
)
```

The database-call duration includes the time the transaction remains open. The API logs its total transaction duration after commit. Compare this with the competing lock request's wait and the transaction age seen in `pg_stat_activity`.

## Production investigation and prevention

1. Inspect `xact_start`, transaction age, session state, and blocking PIDs in `pg_stat_activity`.
2. Find application code that begins a transaction before slow I/O, remote service calls, user interaction, or unnecessary computation.
3. Keep transaction boundaries around only the database work that must be atomic; do not hold locks while waiting on external systems.
4. Set suitable transaction/statement/lock timeouts and propagate request cancellation, while ensuring rollback and connection release on every path.
5. Monitor long transactions and idle-in-transaction sessions. Long transactions can hold connections and locks and delay cleanup of old row versions.
6. Validate the fix under concurrent reads/writes; reducing transaction duration is generally safer than increasing pool size.

## Stop and report

Record:

- Transaction age and state during the app-side wait.
- The acquired pool connection count and the competing lock's wait duration.
- Blocking PIDs and the lock-wait evidence.
- The code boundary that caused the transaction to stay open.
- A safe transaction scope, cancellation/timeout policy, and validation approach.
