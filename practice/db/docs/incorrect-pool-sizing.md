# Production debugging exercise: incorrect pool sizing

## Incident brief

A pool that is too small queues requests inside the application even when PostgreSQL has spare capacity. A pool that is too large can let all application replicas collectively exceed the database connection budget, and can cause PostgreSQL contention when many connections become active. Pool size is a per-process limit, so replica count and other database clients matter.

The local stack runs two API instances. Each instance reads `DB_POOL_MAX_CONNS` and `DB_POOL_MIN_CONNS`; defaults are 20 and 2. The existing `GET /api/v1/simulate/pool-exhaustion` endpoint holds one connection for five seconds. Use short, controlled tests only.

## Start with the default pool

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

Check the per-instance limits and currently acquired connections in Prometheus:

```promql
db_pool_acquired_connections
db_pool_max_connections
```

The default maximum is 20 per API instance (40 across both instances), not 20 for the whole application.

## Reproduce an undersized pool

Stop the stack without deleting its database volume, then restart both API instances with a maximum of two connections each:

```bash
docker compose -f practice/db/docker-compose.yml down
DB_POOL_MAX_CONNS=2 DB_POOL_MIN_CONNS=1 \
  docker compose -f practice/db/docker-compose.yml up --build
```

Send a controlled burst of ten concurrent five-second requests:

```bash
npx autocannon -d 15 -c 10 \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

Only four requests can hold database connections at once across the two instances. The rest wait in their instance's pool. Compare request latency with the acquired/max ratio per instance:

```promql
db_pool_acquired_connections / db_pool_max_connections
```

If pool acquisition is the bottleneck, the acquired count approaches the configured maximum while PostgreSQL still has capacity. Requests waiting in the Go pool do not appear in `pg_stat_activity` yet.

## Inspect an oversized pool budget

Stop the stack, then configure a maximum of 60 connections per instance while keeping the minimum small:

```bash
docker compose -f practice/db/docker-compose.yml down
DB_POOL_MAX_CONNS=60 DB_POOL_MIN_CONNS=2 \
  docker compose -f practice/db/docker-compose.yml up --build
```

The two API instances now have a theoretical combined maximum of 120 connections. PostgreSQL's default `max_connections` is 100, before accounting for exporters, administrative sessions, and other clients. Confirm the server limit:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c 'SHOW max_connections;'
```

Do not generate enough concurrent traffic to open the full oversized pool. Under low, normal traffic, observe that actual acquired/total connections remain far below the configured maximum; a high maximum is capacity the application is permitted to consume, not a count that is necessarily opened immediately. Use the replica-wide connection budget to decide whether that ceiling is safe.

## Interpret and remediate

Before changing pool sizes, record:

- Request latency and throughput under representative concurrency.
- Acquired, idle, total, and maximum connections for each API instance.
- PostgreSQL active sessions, CPU, locks, and connection limit.
- The maximum replica count and connections used by exporters, jobs, and operators.

Estimate the application budget as `replica count × max connections per replica`, then reserve capacity for non-API clients and operational headroom. If a small pool queues work while the database is underutilized, increase it only within that budget. If a large pool is mostly unused or could exceed database capacity during scale-up, lower it. Re-test with realistic traffic and stop the generator if latency or database resource use becomes unsafe.
