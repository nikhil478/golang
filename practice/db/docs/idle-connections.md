# Production debugging exercise: idle connections

## Incident brief

PostgreSQL shows many sessions in `idle` state, but that does not necessarily mean the application is leaking connections. A pool normally keeps released connections open for reuse. The key distinction is whether connections are available and idle in the pool, or remain acquired after their request has finished.

The local API has two instances. Each pgx pool is configured with `MinConns=2`, `MaxConns=20`, a one-hour maximum connection lifetime, and a 15-minute maximum idle time. Use the existing `GET /api/v1/simulate/pool-exhaustion` endpoint to create a short burst of active connections; after the requests finish, observe them return to the idle pool.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

No schema migration is required. The pool settings are in [postgres.go](../internal/database/postgres.go).

## Capture the idle baseline

In Prometheus at `http://localhost:9090`, compare these per-instance metrics:

```promql
db_pool_total_connections
db_pool_idle_connections
db_pool_acquired_connections
db_pool_max_connections
```

The pool maintains a minimum of two connections per API instance. These are expected to be idle when there is no database work.

## Create and observe a short-lived burst

Run a short, modest burst against the existing five-second pool-hold endpoint:

```bash
npx autocannon -d 15 -c 10 \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

Do not raise concurrency for this exercise. While requests are in progress, observe `db_pool_acquired_connections` rise. After they finish, acquired connections should fall and released connections should appear as idle. The pool may keep those connections open for reuse instead of immediately closing them.

Compare API pool metrics with PostgreSQL sessions:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT state, count(*) AS sessions
    FROM pg_stat_activity
    WHERE datname = current_database()
    GROUP BY state
    ORDER BY state;"
```

PostgreSQL `idle` sessions are often healthy pooled connections. The Go pool metrics indicate whether those connections are available (`idle`) or currently held by application work (`acquired`).

## Observe idle cleanup

After the load stops, leave the API idle and watch the pool over time. The configured `MaxConnIdleTime` is 15 minutes; connections beyond the pool's minimum may be closed after that idle period and a pool maintenance pass. At least the configured minimum can remain open. `MaxConnLifetime` can also close old connections regardless of recent use.

Pool behavior is not instantaneous: connection creation, minimum-connection maintenance, lifetime expiry, and metrics scrape timing affect the observed counts. Do not treat a nonzero idle count as a leak by itself.

## Distinguish idle connections from leaks and exhaustion

- **Expected idle pool:** acquired connections return to zero or the normal baseline after work, while reusable connections remain idle.
- **Connection leak:** acquired connections remain elevated after requests complete; compare [connection-leaks.md](./connection-leaks.md).
- **Pool exhaustion:** acquired connections reach the per-process maximum and new requests wait; compare [connection-pool-exhaustion.md](./connection-pool-exhaustion.md).
- **Too many database connections:** total connections across all API replicas and other clients approach PostgreSQL's global limit; compare [too-many-connections.md](./too-many-connections.md).

An idle connection still consumes a PostgreSQL connection slot. Size pools across all replicas and retain operational headroom; do not lower idle time or close idle connections aggressively without measuring connection setup cost and database capacity.

## Stop and report

Record:

- Total, idle, acquired, and maximum connections per API instance before, during, and after the burst.
- PostgreSQL session states over the same time window.
- Whether acquired connections returned to baseline and how long excess idle connections remained.
- Whether the idle count is consistent with the pool's minimum, idle timeout, and lifetime settings.
- Whether the total connection budget remains safe as replicas scale.
