# Production debugging exercise: index fragmentation and bloat

## Incident brief

An event lookup endpoint still uses its B-tree index, but the index has grown inefficient after a retention job repeatedly deleted most of the rows. Storage use remains high, and range lookups may visit more index pages than the surviving data needs. Determine whether the index has become sparse, measure its impact, and compare it with a rebuilt index.

The local-only route `GET /api/v1/simulate/index-bloat` reads the first 50 keys at or above 100,000 from a dedicated 200,000-row fixture. The fixture has an index on `indexed_key`; the exercise creates churn by deleting nine out of every ten rows, then running ordinary `VACUUM`. This is a local learning exercise—do not run the deletion or `REINDEX` steps on production data.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

PostgreSQL init scripts run only when the database volume is first created. For an existing volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/006_create_index_bloat_lab.sql
```

The migration creates and seeds only the dedicated fixture table if it is empty; it does not delete or reset other database data. Confirm the fixture and index:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT count(*) AS rows FROM index_bloat_lab_events; SELECT pg_size_pretty(pg_relation_size('idx_index_bloat_lab_events_key')) AS index_size;"
```

The initial row count should be 200,000. The API is available at `http://localhost:8080`, Prometheus at `http://localhost:9090`, and Grafana at `http://localhost:3000` (local default login: `admin` / `admin`).

## Capture the baseline

Check the endpoint and its returned keys:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/index-bloat
```

For more stable latency measurements, run a modest load before changing the fixture:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/index-bloat
```

Record latency percentiles, requests per second, and errors. Stop the load generator if your machine becomes unresponsive.

Capture the index size and the plan's buffer counts:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pg_size_pretty(pg_relation_size('idx_index_bloat_lab_events_key')) AS index_size;
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT indexed_key
    FROM index_bloat_lab_events
    WHERE indexed_key >= 100000
    ORDER BY indexed_key
    LIMIT 50;"
```

The plan should use `idx_index_bloat_lab_events_key`, often as an index-only scan after vacuum. Record actual rows, shared buffers and execution time. Plans and timings vary with PostgreSQL statistics and cache state.

## Generate index bloat in the fixture

Delete nine out of every ten indexed keys, leaving survivors distributed through the key range. Run ordinary `VACUUM` so dead index entries can be cleaned up, but do not use `VACUUM FULL` (which rewrites the table):

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "DELETE FROM index_bloat_lab_events WHERE indexed_key % 10 <> 0;"
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "VACUUM (ANALYZE) index_bloat_lab_events;"
```

The fixture should now contain 20,000 rows. Compare the index size and query plan with the saved baseline using the same SQL above, then repeat the endpoint load test. Ordinary vacuum can make dead space reusable, but it does not generally compact a B-tree into a smaller relation. The interleaved surviving keys leave many partially filled leaf pages, so the index can remain close to its original size despite having one tenth of the rows.

Inspect the endpoint's database latency in Prometheus at `http://localhost:9090`:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="index_bloat_simulation"
    }[5m])
  )
)
```

The generic Grafana panels for request and database-query p95 include this route and operation. Compare runs over similar windows. Cached data and hardware can hide latency differences; relation size and buffer counts are useful evidence even if wall-clock timings overlap.

## Rebuild and compare

Save the post-vacuum baseline first. Rebuild only this exercise's index:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "REINDEX INDEX idx_index_bloat_lab_events_key;"
```

Repeat the size query, `EXPLAIN (ANALYZE, BUFFERS)` and endpoint load test. Compare:

- Index relation size before churn, after vacuum, and after `REINDEX`.
- Plan type, shared buffers, and execution time.
- Endpoint and database-call p95, request rate, and error rate.
- The cost: `REINDEX` takes locks and I/O; production maintenance needs an appropriate online strategy such as `REINDEX CONCURRENTLY`, capacity planning, and a maintenance window.

The `pg_relation_size` comparison is a simple measure of retained index storage. For deeper page-level analysis, PostgreSQL's optional `pgstattuple` extension provides `pgstatindex`; it is not required by this lab. Do not treat one latency result as proof of production impact—compare representative workloads and page/buffer evidence.

## Reset the local fixture

To repeat from a dense baseline, reset only the lab table and its index. This deletes the fixture data:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "TRUNCATE index_bloat_lab_events RESTART IDENTITY; REINDEX INDEX idx_index_bloat_lab_events_key;"
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/006_create_index_bloat_lab.sql
```

The migration sees the empty table and reseeds it. Do not run these reset commands if you have put non-exercise data in this table.

## Stop and report

Record:

- Baseline, post-vacuum and post-`REINDEX` index sizes.
- The plan, buffer counts and execution time at each stage.
- Endpoint/database latency percentiles, request rate and errors.
- Whether a large retained index footprint corresponded to extra pages touched or measurable latency in this environment.
- Production risks and a safe validation/maintenance approach.
