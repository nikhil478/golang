# Production debugging exercise: connection timeouts

## Incident brief

Requests fail or exceed their latency budget while waiting for a database connection. The timeout may occur before a query starts because the process pool is fully acquired, or while the driver is opening a new network connection. These are different failure stages and need different evidence.

The local route `GET /api/v1/simulate/connection-timeout` limits pool acquisition to one second. Use the existing five-second `/api/v1/simulate/pool-exhaustion` endpoint to occupy the per-process pools and make the acquisition deadline expire. This lab demonstrates pool-acquisition timeouts; it does not simulate DNS, TCP, or TLS timeouts.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

No schema migration is required. Each API pool allows up to 20 connections, and the Compose stack has two API instances.

## Confirm normal behavior

With no load, a connection should be acquired well within the one-second deadline:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/connection-timeout
```

## Reproduce an acquisition timeout

In one terminal, run a short, controlled workload that holds connections for five seconds:

```bash
npx autocannon -d 20 -c 50 \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

While that workload is active, use a second terminal to call the one-second timeout route:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/connection-timeout
```

If both API pools are saturated, the request should return HTTP 503 with `database connection acquisition timed out` after about one second. The timeout route releases its connection normally after success; a timeout while waiting does not acquire or leak one. Keep this test local and stop the generator if the machine becomes unresponsive.

## Observe pool state and latency

In Prometheus at `http://localhost:9090`, compare acquired connections with each pool's maximum:

```promql
db_pool_acquired_connections / db_pool_max_connections
```

Inspect the timeout-route response rate:

```promql
sum by (instance, route, status) (
  rate(http_requests_total{
    route="GET /api/v1/simulate/connection-timeout"
  }[1m])
)
```

And its measured database-call duration:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="connection_timeout_simulation"
    }[1m])
  )
)
```

For a failed acquisition, the duration measures time waiting for the pool and should be near the one-second deadline. Check application logs for `database connection acquisition timed out`, and compare per-instance metrics because the pools are independent.

## Distinguish pool wait from network connect timeout

- **Pool acquisition timeout:** `db_pool_acquired_connections` is near `db_pool_max_connections`; the request waits for a pool slot before a query can run. This is what the exercise forces.
- **Network connection timeout:** the pool may have capacity, but a new driver connection cannot complete DNS resolution, TCP establishment, TLS negotiation, or authentication before its deadline. Investigate driver errors, network telemetry, and PostgreSQL connection logs.
- **Database overload or server limit:** new connections are rejected or queries are slow; inspect PostgreSQL capacity, active sessions, and connection errors.

Use the request context to bound acquisition and query work, propagate cancellation, and return a clear timeout response. Tune pool sizes only against the database-wide connection budget; increasing them can move the queue into PostgreSQL and make the incident worse.

## Stop and report

Record:

- HTTP status and elapsed time for the normal and saturated calls.
- Per-instance acquired/max connections during the timeout.
- Whether a query started or the request timed out while waiting for a pool slot.
- Timeout logs and request/database latency metrics.
- The evidence needed to distinguish pool wait from driver/network connection establishment.
- The safe timeout, retry, and pool-sizing policy for the real service.
