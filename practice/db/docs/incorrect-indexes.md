# Production debugging exercise: incorrect index

## Beginner walkthrough

Follow these steps in order. You will first measure the intentionally incorrect index, then add a better index and repeat the measurements. Do not create the better index until you have saved the baseline.

### 1. Open a terminal at the repository root

In VS Code, choose **Terminal → New Terminal**. The repository root is the `golang` folder. Check that the terminal is in the right place:

```bash
pwd
test -f practice/db/docker-compose.yml && echo "Repository root OK"
```

If the check fails, change to your repository folder:

```bash
cd /Users/nikhilmatta/dev/projects/golang
```

### 2. Start the API, database, and monitoring tools

Run:

```bash
docker-compose -f practice/db/docker-compose.yml up -d --build
```

Wait for the containers to start, then check their status:

```bash
docker-compose -f practice/db/docker-compose.yml ps
```

The PostgreSQL container should be running. The API instances, Prometheus, and Grafana should also be running.

### 3. Create the fixture in an existing database

If this is the first time this database volume has been started, the fixture migration runs automatically. If you have used this lab before, PostgreSQL does not rerun its init scripts when it reuses an existing volume. Apply the migration manually:

```bash
docker-compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/005_create_index_lab_events.sql
```

This command is safe to repeat: it does not delete database data, and the fixture is seeded only if its table is empty.

Check that the exercise has data and matching events:

```bash
docker-compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT count(*) AS matching_events FROM index_lab_events WHERE tenant_id = 7 AND status = 'open';"
```

The result should be greater than zero (the fixture is designed to return about 500 matches).

If you already tried the optional comparison in an earlier session, remove only its candidate index before capturing a fresh baseline:

```bash
docker-compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "DROP INDEX IF EXISTS idx_index_lab_events_tenant_status_created_at;"
```

### 4. Check that the API responds

Run:

```bash
curl -sS -o /dev/null -w 'HTTP status: %{http_code}; request time: %{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/incorrect-index
```

An HTTP status of `200` means the request succeeded. The endpoint returns the newest 50 matching events.

### 5. Capture the before-index load-test baseline

Do this **before** creating the candidate index. In the terminal, run:

```bash
npx autocannon -d 120 -c 10 http://localhost:8080/api/v1/simulate/incorrect-index
```

This sends requests for two minutes using 10 connections. Write down the latency percentiles, average latency, and requests per second from the output. If your computer becomes slow, stop the test with **Ctrl+C**.

### 6. Look at the metrics in Prometheus

1. Open **http://localhost:9090** in your browser.
2. Click the query box near the top of the page.
3. Paste this query and click **Execute**:

   ```promql
   histogram_quantile(
     0.95,
     sum by (instance, route, le) (
       rate(http_request_duration_seconds_bucket{
         route="GET /api/v1/simulate/incorrect-index"
       }[5m])
     )
   )
   ```

4. Choose **Table** to see a value for each API instance, or **Graph** to see the latency over time.
5. Replace the query with the one below and click **Execute** to see just the database-call latency:

   ```promql
   histogram_quantile(
     0.95,
     sum by (instance, operation, le) (
       rate(db_query_duration_seconds_bucket{
         operation="incorrect_index_simulation"
       }[5m])
     )
   )
   ```

The p95 value is the latency below which 95% of requests or database calls completed. If the result is empty, send a few requests and wait at least one scrape interval before trying again.

### 7. Find the new panels in Grafana

1. Open **http://localhost:3000**.
2. Sign in with the local lab account: username `admin`, password `admin`.
3. Open **Dashboards** from the left-hand menu.
4. Select **Go API Overview**.
5. Scroll down to the last row for **Incorrect-index endpoint latency p95** and **Incorrect-index database query latency p95**.

If the panels do not show data yet, run the load test, wait a few seconds, then refresh the dashboard. If the panels are still missing after refreshing, restart Grafana and reload the page:

```bash
docker-compose -f practice/db/docker-compose.yml restart grafana
```

These panels show p95 by API instance; the general request-rate, 5xx, and connection-pool panels provide extra context.

### 8. Check the application logs

In a terminal at the repository root, run:

```bash
docker-compose -f practice/db/docker-compose.yml logs --since 5m api-1 api-2
```

Find entries containing `incorrect_index_simulation`. The `duration_ms` field is the database-call duration, and `rows` should be `50`. The `tenant_id` should be `7` and `status` should be `open`.

### 9. Inspect PostgreSQL's plan before changing the index

Connect to the database:

```bash
docker-compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks
```

You will see a `tasks=#` prompt. Paste this query and press Enter:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, tenant_id, status, details, created_at
FROM index_lab_events
WHERE status = 'open' AND tenant_id = 7
ORDER BY created_at DESC
LIMIT 50;
```

Look for `idx_index_lab_events_status_created_at`. If it is used, check whether `status` is under `Index Cond` but `tenant_id` is under `Filter`. That means PostgreSQL still reads and discards entries for other tenants. You may instead see a sequential scan; the plan can vary with PostgreSQL's estimates and machine state. Record the plan and execution time. Type `\q` to leave the PostgreSQL prompt.

### 10. Add the candidate index and compare

Only after saving your baseline, reconnect to PostgreSQL using the command in step 9 and run:

```sql
CREATE INDEX idx_index_lab_events_tenant_status_created_at
    ON index_lab_events (tenant_id, status, created_at DESC);

ANALYZE index_lab_events;
```

Run the same `EXPLAIN (ANALYZE, BUFFERS)` query again. Then run the same autocannon command and check the same Prometheus queries and Grafana panels. Compare the before and after results:

- Did the plan use the new index?
- Are both `tenant_id` and `status` in `Index Cond`?
- Did the sort disappear or did fewer rows need to be filtered?
- Did execution time and endpoint/database p95 decrease?
- Did requests per second improve without increasing errors?

The new index uses storage and adds work to writes, so treat this as a local learning exercise—not an automatic production change. To repeat the original baseline, remove only the candidate index, run the baseline again, and recreate it:

```sql
DROP INDEX IF EXISTS idx_index_lab_events_tenant_status_created_at;
```

## Incident brief

The tenant event-search endpoint is slower than expected even though the database has an index for open events. The API runs as two instances behind Nginx and shares PostgreSQL. Your task is to determine whether the existing index matches the query's filters and ordering, then compare it with a better index using query plans, metrics and logs.

The local-only route `GET /api/v1/simulate/incorrect-index` searches a seeded 200,000-row `index_lab_events` table for the newest 50 open events belonging to tenant 7. The table intentionally has an index on `(status, created_at DESC)`: it can filter by status and provide the requested ordering, but it does not include `tenant_id`. Do not add or replace indexes until you have captured the baseline.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

PostgreSQL init scripts run only when the database volume is first created. If your volume already exists, apply the new exercise migration once:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/005_create_index_lab_events.sql
```

The migration creates the fixture, seeds it only if the table is empty, creates the intentionally incomplete index, and runs `ANALYZE`. It does not delete or reset other database data.

Check that the API is reachable at `http://localhost:8080`, Prometheus at `http://localhost:9090`, and Grafana at `http://localhost:3000` (local default login: `admin` / `admin`). Prometheus already scrapes `/metrics` from both API instances. The new operation uses the existing `http_request_duration_seconds` and `db_query_duration_seconds` metrics, so no extra Prometheus target is required.

Verify that matching rows exist before generating traffic:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT count(*) FROM index_lab_events WHERE tenant_id = 7 AND status = 'open';"
```

The count should be greater than zero.

## Reproduce the symptom

Send one request and note its status and latency:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/incorrect-index
```

Then run a controlled load:

```bash
npx autocannon -d 120 -c 10 http://localhost:8080/api/v1/simulate/incorrect-index
```

Start with modest concurrency, and stop the generator if your machine becomes unresponsive. Record percentiles, request rate and errors. The response should return 50 events.

## Monitor in Grafana and Prometheus

Open Grafana at `http://localhost:3000`, sign in with the local lab credentials, and open the provisioned **Go API Overview** dashboard. The final row contains:

- **Incorrect-index endpoint latency p95** — full request latency by API instance.
- **Incorrect-index database query latency p95** — measured database-call latency by API instance.

The general HTTP request-rate, 5xx, and pool panels help determine whether the problem is isolated to this route or related to wider API/database pressure. Grafana dashboards are provisioned from `grafana/dashboards/go-api.json`.

You can run these queries directly in Prometheus at `http://localhost:9090`:

```promql
# Endpoint p95, split by API instance
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route="GET /api/v1/simulate/incorrect-index"
    }[5m])
  )
)
```

```promql
# Database-call p95, split by API instance
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="incorrect_index_simulation"
    }[5m])
  )
)
```

```promql
# Failed responses for this route
sum by (instance) (
  rate(http_requests_total{
    route="GET /api/v1/simulate/incorrect-index",
    status=~"5.."
  }[1m])
)
```

## Investigate the plan and logs

The API writes one structured `database query completed` log for each successful query, including the operation, duration, number of rows, tenant and status. Review recent logs:

```bash
docker compose -f practice/db/docker-compose.yml logs --since 5m api-1 api-2
```

Connect to PostgreSQL:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks
```

At the `tasks=#` prompt, inspect the exact query shape:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, tenant_id, status, details, created_at
FROM index_lab_events
WHERE status = 'open' AND tenant_id = 7
ORDER BY created_at DESC
LIMIT 50;
```

Look for either a sequential scan, or an index scan using `idx_index_lab_events_status_created_at` where `status` appears under `Index Cond` but `tenant_id` appears under `Filter`. In the latter case, the database can use the index for status and ordering but still reads and discards entries for other tenants. `Rows Removed by Filter`, actual rows, buffers, and execution time show how much work that causes. A plan can vary with PostgreSQL version, statistics, cache state and machine resources; use the actual plan rather than assuming a specific scan type.

## Optional index comparison

Save the baseline plan and load-test results before adding the candidate index:

```sql
CREATE INDEX idx_index_lab_events_tenant_status_created_at
    ON index_lab_events (tenant_id, status, created_at DESC);

ANALYZE index_lab_events;
```

Repeat the same `EXPLAIN (ANALYZE, BUFFERS)` query and controlled load. The candidate index puts the equality filters first and the requested sort column last. Look for both filter conditions in `Index Cond`, no separate sort, fewer buffers/filtered rows, and lower endpoint and database p95. Compare results over similar load windows; single-run timings are noisy.

Indexes consume storage and add write/maintenance work. This lab demonstrates why index column order matters; it is not a universal prescription. Validate production query plans and workload before proposing DDL. To repeat the original baseline in the local lab, drop only the candidate index, rerun the measurements, then recreate it:

```sql
DROP INDEX IF EXISTS idx_index_lab_events_tenant_status_created_at;
```

## Stop and report

Record:

- Route, load window, concurrency, request rate, latency percentiles and errors.
- Endpoint p95 versus database-call p95, by API instance.
- Log durations and returned row count.
- Whether the plan used the existing index, and whether `tenant_id` was an index condition or a filter.
- Before/after plan, buffer, and load-test evidence if you tried the candidate index.
- Remaining hypotheses, operational risks and production-safe validation needed.
