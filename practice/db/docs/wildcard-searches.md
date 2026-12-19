# Production debugging exercise: wildcard searches

## Incident brief

A search endpoint filters text with a pattern that begins with `%`. A conventional B-tree index cannot seek to a known prefix for a predicate such as `ILIKE '%timeout%'`, so PostgreSQL may scan the full table even when few rows match.

The local fixture contains 250,000 messages, of which 250 contain the word `timeout`. `GET /api/v1/simulate/wildcard-search` runs this leading-wildcard search and returns up to 50 matches. First inspect the plan without an index, then check whether an ordinary B-tree helps, and finally compare a trigram GIN index.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/012_create_wildcard_search_lab.sql
```

Verify the fixture size and selectivity:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT count(*) AS total_rows,
           count(*) FILTER (WHERE message ILIKE '%timeout%') AS matching_rows
    FROM wildcard_search_lab_records;
    SELECT indexname
    FROM pg_indexes
    WHERE tablename = 'wildcard_search_lab_records';"
```

Expect 250,000 total rows, 250 matches, and only the primary-key index.

## Capture the baseline

Call the endpoint and run a modest load test. Record latency percentiles, request rate, and errors:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/wildcard-search
npx autocannon -d 60 -c 5 \
  http://localhost:8080/api/v1/simulate/wildcard-search
```

Inspect the query plan:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT id, message
    FROM wildcard_search_lab_records
    WHERE message ILIKE '%timeout%'
    ORDER BY id
    LIMIT 50;"
```

`EXPLAIN ANALYZE` executes the query, so run it only against this local lab. Record the scan type, actual rows, rows removed by the filter, buffers, and execution time. Before adding a text-search index, a sequential scan is expected.

## Verify the B-tree limitation

Create a regular B-tree index and repeat the plan. It does not provide an index range for a pattern with a leading wildcard:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    CREATE INDEX idx_wildcard_search_message_btree
    ON wildcard_search_lab_records (message);
    ANALYZE wildcard_search_lab_records;"
```

The planner should still scan and filter the table for `ILIKE '%timeout%'`. Remove this demonstration index before continuing:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "DROP INDEX idx_wildcard_search_message_btree;"
```

For a prefix pattern such as `message LIKE 'Database timeout%'`, a B-tree may be usable with a suitable operator class and collation. That is a different search requirement; do not change the pattern just to make an index usable if substring matching is required.

## Compare with a trigram index

PostgreSQL's `pg_trgm` extension provides trigram operators and index support for `LIKE` and `ILIKE` patterns, including leading wildcards. Enable it and create a GIN index for the searched column:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    CREATE EXTENSION IF NOT EXISTS pg_trgm;
    CREATE INDEX idx_wildcard_search_message_trgm
    ON wildcard_search_lab_records
    USING GIN (message gin_trgm_ops);
    ANALYZE wildcard_search_lab_records;"
```

If extension creation fails because `pg_trgm` is unavailable in the PostgreSQL image, install/enable the matching PostgreSQL contrib package for that image before continuing. Repeat the same `EXPLAIN (ANALYZE, BUFFERS)` query and endpoint load test. Look for a bitmap index scan and recheck, actual rows, buffers, and execution time. The GIN index filters candidate matches; PostgreSQL may still sort matching rows by `id` before applying the limit.

In Prometheus at `http://localhost:9090`, compare database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="wildcard_search_simulation"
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
      route="GET /api/v1/simulate/wildcard-search"
    }[5m])
  )
)
```

The API log reports the search pattern, query duration, and rows returned. Query counts are exposed as `db_queries_total`.

## Production investigation and trade-offs

1. Capture the actual predicate, matching rate, query plan, and representative search terms. A leading wildcard is not automatically a problem if the table is small or most rows match.
2. Confirm whether the product needs prefix, substring, or full-text semantics. B-tree prefix lookup, trigram substring matching, and full-text search solve different problems.
3. Consider `pg_trgm` GIN/GiST indexes for substring `LIKE`/`ILIKE` searches; compare index size, write amplification, recheck work, and query latency.
4. Very short patterns may not provide enough trigrams to be selective. Test the actual supported search lengths and behavior.
5. Keep result limits and query timeouts appropriate, and ensure the search remains parameterized.
6. Validate query plans and workload impact with production-like data before rollout.

## Reset the local fixture

Remove only the trigram index created by this exercise:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "DROP INDEX IF EXISTS idx_wildcard_search_message_trgm; ANALYZE wildcard_search_lab_records;"
```

The extension remains enabled so other database objects can continue using it.

## Stop and report

Record:

- Total rows and matching-row count.
- Baseline, B-tree, and trigram query plans, including scan type, rows, buffers, and execution time.
- Endpoint/database latency percentiles, request rate, and errors.
- Whether the trigram index is used for the real search pattern and whether sorting remains.
- Index size/write-cost considerations and the production search semantics required.
