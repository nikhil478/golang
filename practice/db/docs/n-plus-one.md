# Production debugging exercise: N+1 queries

## Incident brief

A catalog endpoint becomes progressively slower as the number of returned authors increases. The API first loads a list of authors, then executes one additional query for every author to load that author's books.

The local fixture has 50 authors and 20 books per author. The route `GET /api/v1/simulate/n-plus-one` makes 51 database queries for this fixed response: one for the authors and one for each author. The route `GET /api/v1/simulate/n-plus-one-fixed` loads the same result with one join query. This is a local comparison; do not treat the route names or fixture size as a production baseline.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/007_create_n_plus_one_lab.sql
```

Verify that both tables and the fixture data exist:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT (SELECT count(*) FROM n_plus_one_authors) AS authors, (SELECT count(*) FROM n_plus_one_books) AS books;"
```

The result should be 50 authors and 1,000 books.

## Reproduce the baseline

Send one request to the N+1 route:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/n-plus-one
```

Run a modest load test and record latency percentiles and request rate:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/n-plus-one
```

The API log for this request should report `query_count` as `51`, one parent query plus 50 child queries. The response contains 50 authors.

## Inspect query counts and latency

Open Prometheus at `http://localhost:9090` and compare database query rates:

```promql
sum by (instance, operation) (
  rate(db_queries_total{operation=~"n_plus_one.*_simulation"}[1m])
)
```

At steady concurrency, the N+1 operation should execute substantially more database queries per second than the fixed operation. Compare endpoint latency:

```promql
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route=~"GET /api/v1/simulate/n-plus-one(-fixed)?"
    }[5m])
  )
)
```

Review application logs from both API instances:

```bash
docker compose -f practice/db/docker-compose.yml logs --since 5m api-1 api-2
```

Find `n_plus_one_simulation` and compare its `query_count` and `duration_ms` with `n_plus_one_fixed_simulation`.

## Compare with the batched implementation

Run the fixed route with the same type of load test:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/n-plus-one-fixed
```

The fixed route uses one join query and returns the same author/book shape. Its log should report `query_count` as `1`.

Compare plans and actual row counts in PostgreSQL:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT a.id, a.name, b.id, b.title, b.published_at
FROM n_plus_one_authors AS a
LEFT JOIN n_plus_one_books AS b ON b.author_id = a.id
WHERE a.id <= 50
ORDER BY a.id, b.id;
```

Look for an index scan or index-only plan on `n_plus_one_books.author_id`, total buffer activity, and execution time. The join itself is not automatically faster in every workload; compare it using representative result sizes and concurrency.

## Production investigation and fixes

For an N+1 in application code:

1. Use the query log or database trace to count actual statements for one request.
2. Find the parent loop or ORM relationship lazy load.
3. Prefer one join for bounded data or a batched `WHERE ... IN (...)` query for larger result sets.
4. Paginate the parent result and keep batch sizes bounded.
5. Add a relationship index when the lookup column is not already indexed.
6. Preload/aggregate or use a read model for frequently requested nested data.
7. Add request-level database query-count or statement metrics so regressions are visible.

Do not increase the pool size or add retries as the primary fix. Those changes may absorb latency and can amplify database load.

## Stop and report

Record:

- Request latency, request rate and errors for both routes.
- `query_count` for the N+1 and fixed implementations.
- Database query-rate and total database duration.
- The join plan, buffer counts and execution time.
- Whether the fixture size is representative of the suspected production response size.
- The safest code change and a rollback or staged validation plan.
