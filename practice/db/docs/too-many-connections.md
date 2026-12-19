# Production debugging exercise: too many database connections

## Incident brief

The database reaches its global connection limit as application replicas and other clients open connections. This differs from a single process exhausting its own pool: the combined connection demand across replicas exceeds what PostgreSQL can accept, so new connection attempts fail even when an individual pool has not reached its configured maximum.

The standard local stack runs two API instances, each with a maximum pool size of 20 connections. This exercise overlays a PostgreSQL `max_connections` value of 30, lower than the combined API pool capacity alone (40), before accounting for monitoring and administrative clients. It uses the existing `/api/v1/simulate/pool-exhaustion` endpoint to hold connections briefly.

This configuration is for local learning only. It can cause connection failures for the API and monitoring services; do not apply it to a shared or production database.

## Start with the constrained connection limit

From the repository root, start the base stack with the override:

```bash
docker compose \
  -f practice/db/docker-compose.yml \
  -f practice/db/docker-compose.too-many-connections.yml \
  up --build -d
```

Changing `max_connections` requires PostgreSQL to restart. The override recreates the PostgreSQL container with the lower setting and preserves the existing database volume.

Confirm the server limit and current connection count:

```bash
docker compose \
  -f practice/db/docker-compose.yml \
  -f practice/db/docker-compose.too-many-connections.yml \
  exec postgres psql -U app -d tasks -c "
    SHOW max_connections;
    SELECT state, count(*) AS connections
    FROM pg_stat_activity
    WHERE datname = current_database()
    GROUP BY state
    ORDER BY state;"
```

Expect `max_connections` to be 30. Note that `pg_stat_activity` includes the `psql` session running this inspection.

## Reproduce server-wide connection pressure

First send one request to confirm the hold endpoint is available:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

Then generate a short, controlled workload. The API pools can request up to 40 connections total, while PostgreSQL can accept only 30:

```bash
npx autocannon -d 20 -c 50 \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

Each request holds its acquired database connection for five seconds. Keep this test local and short; stop it if the machine becomes unresponsive. Some requests may fail while PostgreSQL rejects new connections. Do not run other connection-leak or heavy-load exercises at the same time.

## Observe the failure

Compare acquired and maximum pool connections for each API instance:

```promql
db_pool_acquired_connections / db_pool_max_connections
```

Check 5xx rates for the simulation endpoint:

```promql
sum by (instance, route) (
  rate(http_requests_total{
    route="GET /api/v1/simulate/pool-exhaustion",
    status=~"5.."
  }[1m])
)
```

PostgreSQL's active and total connections can be inspected with:

```bash
docker compose \
  -f practice/db/docker-compose.yml \
  -f practice/db/docker-compose.too-many-connections.yml \
  exec postgres psql -U app -d tasks -c "
    SELECT count(*) AS current_connections,
           current_setting('max_connections')::integer AS max_connections
    FROM pg_stat_activity
    WHERE datname = current_database();
    SELECT application_name, state, count(*) AS connections
    FROM pg_stat_activity
    WHERE datname = current_database()
    GROUP BY application_name, state
    ORDER BY application_name, state;"
```

Correlate API errors and per-instance pool state with `pg_stat_activity`. A pool can be below its own maximum while its attempt to create another server connection is rejected, because all application instances and other clients share PostgreSQL's global limit.

## Restore the normal configuration

Stop the load generator. Recreate PostgreSQL and the API instances using only the base Compose file; this removes the low connection override without deleting database data:

```bash
docker compose -f practice/db/docker-compose.yml \
  up -d --build --force-recreate postgres api-1 api-2
```

Confirm the configured PostgreSQL connection limit is back to its normal default:

```bash
docker compose -f practice/db/docker-compose.yml \
  exec postgres psql -U app -d tasks -c "SHOW max_connections;"
```

## Production investigation

1. Calculate total possible connections across every replica, worker, migration process, monitoring agent, and administrative client—not just one application pool.
2. Compare that budget with PostgreSQL's `max_connections` and reserved slots.
3. Check current/active sessions, connection errors, pool sizes, and replica counts during the incident.
4. Right-size per-process pools against database capacity and expected replica scaling; leave headroom for operations and failover.
5. Consider a connection pooler such as PgBouncer when the application needs many client connections but PostgreSQL should maintain fewer server connections.
6. Do not increase `max_connections` blindly: more backends consume memory and can worsen database contention.

## Stop and report

Record:

- The PostgreSQL limit and connection count before and during the test.
- Per-instance acquired/max connections and API 5xx rate.
- PostgreSQL connection errors and which clients consume slots.
- Whether demand exceeded the database-wide budget despite per-process pool limits.
- A safe connection budget per replica and the operational headroom required.
