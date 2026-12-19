# Production debugging exercise: unbounded queries

## Incident brief

An API endpoint returns every row from a records table even though a client view only needs a small page. The database, Go process, and network all do unnecessary work: PostgreSQL reads 100,000 rows, the handler retains them while encoding the response, and the client receives a large payload.

The local fixture contains 100,000 records. `GET /api/v1/simulate/unbounded-query` returns the entire table; `GET /api/v1/simulate/bounded-query` returns the first 100 rows using the same stable `id` ordering. Use the paired routes to compare row count, payload size, database time, and end-to-end response latency.

Run the unbounded endpoint only against this local lab and use low concurrency. Do not expose it publicly or run a high-concurrency load test; its purpose is to demonstrate avoidable resource use.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/014_create_unbounded_query_lab.sql
```

The migration seeds only the dedicated fixture table if it is empty; it does not alter other database data. Confirm the row count:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT count(*) AS total_rows FROM unbounded_query_lab_records;"
```

Expect 100,000 rows.

## Compare response size and latency

Measure each response without saving its body:

```bash
curl -sS -o /dev/null \
  -w 'unbounded status=%{http_code} bytes=%{size_download} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/unbounded-query
curl -sS -o /dev/null \
  -w 'bounded status=%{http_code} bytes=%{size_download} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/bounded-query
```

The first request returns all 100,000 records; the bounded route returns 100. Record bytes transferred and end-to-end time. If you run a load test, keep the unbounded route to one client:

```bash
npx autocannon -d 20 -c 1 http://localhost:8080/api/v1/simulate/unbounded-query
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/bounded-query
```

Stop the load test if local memory or CPU pressure becomes noticeable.

## Inspect the database work

Run the plans against the local fixture:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT id, title, details
    FROM unbounded_query_lab_records
    ORDER BY id;"
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT id, title, details
    FROM unbounded_query_lab_records
    ORDER BY id
    LIMIT 100;"
```

`EXPLAIN ANALYZE` executes the query, so run these only against the local lab. Compare actual rows, buffers, and execution time. The unbounded query must read all rows to return them; `LIMIT 100` lets the bounded query stop after its page.

The handler collects rows before JSON encoding, so the full response also consumes Go heap and encoding memory. Database-query duration does not include the full response serialization and transfer; compare it with end-to-end HTTP latency and response bytes.

## Observe API metrics

In Prometheus at `http://localhost:9090`, compare database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation=~"(unbounded|bounded)_query_simulation"
    }[5m])
  )
)
```

Compare endpoint p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route=~"GET /api/v1/simulate/(unbounded|bounded)-query"
    }[5m])
  )
)
```

The API logs include the operation and number of rows returned. Watch Go heap/GC metrics and network transfer as well as database time.

## Production investigation and safer patterns

1. Capture the SQL, actual row count, selected columns, response size, and client requirement.
2. Apply the narrowest correct `WHERE` predicates and select only fields the client needs.
3. Bound page size and use deterministic keyset/cursor pagination for sequential navigation; enforce a maximum even when clients request larger pages.
4. Use server-side aggregates or dedicated export/report workflows when clients legitimately need large datasets.
5. Streaming can reduce application buffering for exports, but it does not reduce database work or network volume and must handle cancellation and partial responses.
6. Measure database time, serialization time, bytes sent, Go heap/GC, and client latency before and after the change.

## Stop and report

Record:

- Rows and response bytes returned by each route.
- Plan rows, buffers, and database execution time.
- End-to-end latency and relevant Go heap/GC observations.
- Whether the client truly needs all rows and which filters, fields, page limits, or export flow are appropriate.
- The maximum response size/page policy and any compatibility impact.
