# Production debugging exercise: inefficient pagination

## Incident brief

A feed endpoint remains fast on its first pages but slows down as users move deeper into the result set. The query orders records by their primary key and uses a large `OFFSET`, so PostgreSQL still has to walk past all preceding entries before returning the requested page.

The local fixture contains 300,000 records. `GET /api/v1/simulate/inefficient-pagination` returns 50 rows after skipping 250,000 rows. `GET /api/v1/simulate/keyset-pagination` returns the same page using `id > after_id`, allowing the primary-key index to seek directly to the next range.

These routes illustrate pagination cost, not a universal performance guarantee. Measure plans and latency against realistic table sizes and data distributions.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/010_create_pagination_lab.sql
```

Verify the fixture size and page boundary:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT count(*) AS total_rows, min(id) AS first_id, max(id) AS last_id
    FROM pagination_lab_records;
    SELECT min(id) AS first_page_id, max(id) AS last_page_id
    FROM (
      SELECT id
      FROM pagination_lab_records
      ORDER BY id
      LIMIT 50 OFFSET 250000
    ) AS page;"
```

Expect 300,000 rows, with the deep page spanning IDs 250001 through 250050.

## Capture the baseline

Call the offset and keyset routes with their default matching page positions:

```bash
curl -sS -o /dev/null -w 'offset status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/inefficient-pagination
curl -sS -o /dev/null -w 'keyset status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/keyset-pagination
```

Both responses contain 50 records. The offset route accepts `?offset=250000`; the keyset route accepts `?after_id=250000`. Position values must be non-negative integers.

Run each route under the same modest load and compare latency percentiles, request rate, and errors:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/inefficient-pagination
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/keyset-pagination
```

Application logs report `inefficient_pagination_simulation` or `keyset_pagination_simulation`, query duration, rows returned, and the requested offset/cursor. Query counts are exposed as `db_queries_total`.

## Inspect query plans

Run both plans against the local fixture:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, payload
FROM pagination_lab_records
ORDER BY id
LIMIT 50 OFFSET 250000;

EXPLAIN (ANALYZE, BUFFERS)
SELECT id, payload
FROM pagination_lab_records
WHERE id > 250000
ORDER BY id
LIMIT 50;
```

`EXPLAIN ANALYZE` executes the query, so run this only against the local lab. Compare actual rows visited, buffers, execution time, and whether both plans use the primary-key index. The offset plan must step over the skipped rows; the keyset plan can seek beyond the cursor and read only the next page.

In Prometheus at `http://localhost:9090`, compare database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation=~"(inefficient|keyset)_pagination_simulation"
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
      route=~"GET /api/v1/simulate/(inefficient|keyset)-pagination"
    }[5m])
  )
)
```

## Production investigation and design trade-offs

1. Capture the real query, ordering columns, page size, typical depth, query plan, and latency distribution.
2. Ensure pagination uses a deterministic order. Add a unique tie-breaker when ordering by a non-unique column.
3. Use keyset/seek pagination for deep sequential navigation, with a cursor containing the last ordered key(s) and an index that supports the filter and ordering.
4. Keep offset pagination for shallow pages or when arbitrary page-number jumps are a product requirement; bound the page size and consider limiting maximum offset.
5. Account for concurrent inserts/deletes: keyset pagination avoids offset shifting, but snapshot consistency across requests needs a separate design if required.
6. Preserve authorization and filter predicates in both the cursor query and any supporting index.

## Stop and report

Record:

- The fixture size and IDs returned by both routes.
- Plan rows visited, buffers, and execution time for each strategy.
- Endpoint/database latency percentiles, request rate, and errors.
- Whether keyset pagination is compatible with the endpoint's navigation and consistency requirements.
- The production-safe index, cursor shape, and rollout approach.
