# Production debugging exercise: parameter-sensitive plans

## Incident brief

The same parameterized query is fast for most tenants but slow for one high-volume tenant. The table is highly skewed: one tenant owns most rows, while many tenants have only one. A custom plan can use the actual parameter value to choose an access path, but a generic prepared-statement plan cannot specialize for each value and may be poor for the outlier.

The local fixture contains 600,000 rows: tenant 1 has 540,000 rows, and each tenant from 2 through 60,001 has one row. A B-tree index and fresh statistics are present. `GET /api/v1/simulate/parameter-sensitive-plan?tenant_id=...` executes the same parameterized count-and-sum query for either a hot or rare tenant.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/016_create_parameter_sensitive_plan_lab.sql
```

The migration seeds only the dedicated fixture table if it is empty; it does not alter other database data. Verify the skew:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT tenant_id, count(*) AS rows
    FROM parameter_sensitive_lab_events
    WHERE tenant_id IN (1, 42)
    GROUP BY tenant_id
    ORDER BY tenant_id;
    SELECT count(*) AS total_rows
    FROM parameter_sensitive_lab_events;"
```

Expect 600,000 total rows, 540,000 for tenant 1, and one for tenant 42.

## Compare endpoint behavior

Call the same route with hot and rare parameter values:

```bash
curl -sS -w '\nhot status=%{http_code} total=%{time_total}s\n' \
  'http://localhost:8080/api/v1/simulate/parameter-sensitive-plan?tenant_id=1'
curl -sS -w '\nrare status=%{http_code} total=%{time_total}s\n' \
  'http://localhost:8080/api/v1/simulate/parameter-sensitive-plan?tenant_id=42'
```

The SQL and response shape are the same; only the parameter differs. The API uses a parameterized query and pgx's statement cache. Since requests may use different pool connections, the endpoint comparison is workload evidence, not a guarantee that every request used a generic plan. The query duration is recorded as `parameter_sensitive_plan_simulation`; the tenant ID is logged but is not a metric label.

## Compare custom and generic plans

Use one local `psql` session to control plan selection explicitly. This makes the impact of the parameter value and prepared-plan mode easier to isolate:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    PREPARE tenant_summary(integer) AS
      SELECT COUNT(*), SUM(amount_cents)
      FROM parameter_sensitive_lab_events
      WHERE tenant_id = \$1;

    SET plan_cache_mode = force_custom_plan;
    EXPLAIN (ANALYZE, BUFFERS) EXECUTE tenant_summary(1);
    EXPLAIN (ANALYZE, BUFFERS) EXECUTE tenant_summary(42);

    SET plan_cache_mode = force_generic_plan;
    EXPLAIN (ANALYZE, BUFFERS) EXECUTE tenant_summary(1);
    EXPLAIN EXECUTE tenant_summary(42);

    SELECT name, generic_plans, custom_plans
    FROM pg_prepared_statements
    WHERE name = 'tenant_summary';
    DEALLOCATE tenant_summary;
    RESET plan_cache_mode;"
```

`EXPLAIN ANALYZE` executes the query, so run this only against the local lab. Compare estimated and actual rows, scan type, buffers, and execution time. Custom plans can account for the hot tenant's value and may prefer a sequential scan, while a rare tenant can use the index. A generic plan has one estimate and one plan for both values; it can be much more expensive for the hot tenant. Exact choices depend on PostgreSQL version, statistics, and cost settings.

## Observe API latency

In Prometheus at `http://localhost:9090`, compare database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="parameter_sensitive_plan_simulation"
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
      route="GET /api/v1/simulate/parameter-sensitive-plan"
    }[5m])
  )
)
```

Segment application logs by `tenant_id` when comparing the hot and rare request durations.

## Production investigation and options

1. Capture the exact parameterized SQL and representative values; compare custom and generic plans and estimated-versus-actual rows.
2. Check skew, statistics, and whether values with very different selectivity share the same prepared statement.
3. Confirm the application/driver's statement-cache behavior and whether requests share connections; do not infer generic-plan behavior from a single request.
4. Consider query or schema changes, improved statistics, separate query paths for materially different selectivity classes, or a different index only when supported by plan and workload evidence.
5. PostgreSQL's `plan_cache_mode` can help diagnose custom versus generic plans; forcing a mode globally is not a default fix and may regress other parameter values.
6. Compare CPU, buffers, I/O, and latency under representative concurrency before rollout.

## Stop and report

Record:

- The row counts and latency for hot and rare tenants.
- Custom and generic plan shapes, row estimates, buffers, and execution times.
- Whether the application uses prepared statements and how the pool affects plan reuse.
- Which parameter values are outliers and the safest remediation for each workload class.
