1. Query performance issues


High priority
These are among the most common production database problems.


    Issue	                           What happens in production
Slow queries	                Queries take longer than expected
Missing indexes	                No suitable index exists for a selective query, potentially forcing a scan
Incorrect indexes	            Database cannot efficiently use available indexes
Index fragmentation/bloat	    Indexes consume unnecessary storage and degrade performance
N+1 queries	                    Application executes too many queries for one request
Expensive JOINs	                Large tables produce expensive join operations
Full table scans	            The chosen plan reads every row; investigate whether that is appropriate
Inefficient pagination	        Large OFFSET values cause performance degradation
Sorting without indexes	        Database performs expensive in-memory or disk sorting
Wildcard searches	            Leading wildcard patterns can prevent normal index usage
Excessive aggregation	        Heavy aggregation pipelines consume CPU and memory
Unbounded queries	            Application retrieves more records than necessary
Poor query plans	            Optimizer chooses an inefficient execution plan
Parameter-sensitive plans	    Different parameter values have very different query costs

Interview scenarios:
- An API was responding in 100 ms yesterday but takes 8 seconds today. How would you investigate?
- CPU utilization is 95%, but database traffic hasn't increased. What could be happening?
- A query works quickly with 100 records but becomes extremely slow with 10 million.
- Why does adding an index sometimes make writes slower?


2. Connection management issues
High priority
Particularly important for Go services.
Issue	What happens
Connection pool exhaustion	All available database connections are occupied
Connection leaks	Application doesn't release connections
Too many connections	Database runs out of connection capacity
Idle connections	Connections remain open without useful work
Connection storms	Multiple application instances establish connections simultaneously
Stale connections	Application tries to reuse terminated connections
Connection timeout	Application cannot establish a connection within the configured timeout
Long-running transactions	Connections remain occupied for extended periods
Incorrect pool sizing	Pool is either too small or unnecessarily large
Missing connection lifetime	Connections remain alive beyond infrastructure limits
Database failover connection issues	Application cannot reconnect to the new primary
Pool starvation	A few long-running operations prevent other requests from acquiring connections

Go-specific things to understand:
- database/sql connection pooling.
- SetMaxOpenConns().
- SetMaxIdleConns().
- SetConnMaxLifetime().
- SetConnMaxIdleTime().
- Context cancellation and query timeouts.
- Connection leaks caused by unclosed rows.
- Difference between acquiring a connection and executing a query.
Scenario: Your Go API starts returning context deadline exceeded during peak traffic. Database CPU is only 30%. What would you investigate?
3. Locking and concurrency issues
High priority
These are especially important when multiple application instances modify shared data.
Issue	What happens
Deadlocks	Transactions wait for each other in a circular dependency
Lock contention	Multiple transactions compete for the same lock
Long-held locks	Transactions block other operations
Row-level lock contention	Multiple requests update the same row
Table-level locking	Operations block a large portion of database activity
Hot rows	A frequently updated record becomes a bottleneck
Lost updates	Concurrent writes overwrite one another
Write conflicts	Concurrent operations cannot both commit
Phantom reads	Repeated queries return different matching rows
Non-repeatable reads	A previously read row changes during a transaction
Dirty reads	A transaction reads uncommitted data, where the isolation level permits it
Optimistic locking conflicts	Version checks reject concurrent updates
Pessimistic locking bottlenecks	Explicit locks reduce concurrency

Example: Lost update

Suppose a bank account has ₹1,000.

Two requests execute concurrently:
Concurrent update example
Transaction A
1. Read balance = 1000
2. Subtract 200
3. Write 800

Transaction B
1. Read balance = 1000
2. Subtract 300
3. Write 700



Incorrect final balance: 700 or 800

Expected final balance: 500

Solutions to understand:
- Database transactions.
- Atomic SQL updates.
- Row-level locking (SELECT FOR UPDATE).
- Optimistic concurrency control.
- Version columns.
- Appropriate transaction isolation.
4. Transaction and data consistency issues
Issue	What happens
Partial transaction execution	Some operations succeed while others fail
Incorrect transaction boundaries	Related operations aren't atomic
Transaction timeout	Transaction exceeds its permitted duration
Transaction rollback failure	Application doesn't correctly handle failed transactions
Isolation anomalies	Concurrent transactions produce unexpected results
Dirty writes	Concurrent transactions overwrite uncommitted changes, where permitted
Read skew	Related values are observed from inconsistent points in time
Write skew	Concurrent transactions violate a business invariant
Nested transaction assumptions	Application assumes nested transactions work when they may not
Distributed transaction failure	Multiple services or databases disagree on transaction outcome
Dual-write problem	Database update succeeds but message publishing fails, or vice versa
Idempotency failure	Retried requests produce duplicate operations

Important production scenario:

You have the following workflow:
1. Deduct money from a wallet.
2. Create a transaction record.
3. Publish a RabbitMQ event.
What happens if step 2 succeeds but step 3 fails?

This is where you should understand:
- Transactional outbox pattern.
- Idempotent consumers.
- Retry mechanisms.
- Dead-letter queues.
- Eventual consistency.
This is particularly important in payment-processing systems.
5. Replication and high availability issues
High priority
Issue	What happens
Replication lag	Replica falls behind the primary
Replica unavailable	Read traffic cannot be served by replicas
Primary failure	Writes become unavailable
Failover delay	Application experiences downtime during promotion
Split-brain	Multiple nodes incorrectly believe they are primary
Stale reads	Replica returns outdated information
Replication slot growth	PostgreSQL WAL accumulates because a replication slot isn't advancing
Replica inconsistency	Replicas temporarily return different results
Failover connection failures	Applications continue using an old primary
Replication bandwidth bottleneck	Replicas cannot keep up with write volume
Synchronous replication latency	Commit latency increases while waiting for replicas
Quorum failure	Cluster cannot safely establish the required consensus

Example:

A user updates their profile successfully.

The application redirects them to the profile page, but the read query goes to a replica.

The replica hasn't received the update yet.

The user sees old information.

This is called a read-after-write consistency problem.

Possible solutions:
- Route immediate reads to the primary.
- Use session consistency mechanisms.
- Wait for replication confirmation where supported.
- Design the application to tolerate eventual consistency.
6. Storage and disk-related issues
Issue	What happens
Disk space exhaustion	Database cannot write new data
WAL growth	PostgreSQL write-ahead logs consume excessive storage
Transaction log accumulation	Logs aren't truncated or recycled as expected
Database file growth	Data files consume increasing storage
Index bloat	Indexes consume more space than necessary
Table bloat	Dead tuples increase table storage
Temporary disk exhaustion	Large sorts or aggregations consume temporary storage
IOPS exhaustion	Disk cannot handle the required number of operations
High disk latency	Queries slow down because storage is responding slowly
Checkpoint pressure	Frequent or expensive checkpoints impact performance
Backup storage exhaustion	Backups fail due to insufficient capacity
Slow vacuum	Dead tuples accumulate faster than they are cleaned

Scenario: Database CPU is 20%, memory is available, but query latency increases significantly.

Possible root causes:
- Disk I/O saturation.
- Storage latency.
- IOPS limits.
- Excessive temporary file generation.
- Checkpoint activity.
7. Memory and resource exhaustion
Issue	What happens
Database memory exhaustion	Database cannot allocate required memory
Excessive work memory	Concurrent operations consume too much memory
Buffer cache misses	More reads must go to disk
Cache eviction pressure	Frequently accessed pages get evicted
Large aggregation memory usage	Aggregation operations consume excessive memory
Sort memory exhaustion	Sorting spills to disk
Too many concurrent queries	Memory consumption grows significantly
Memory fragmentation	Allocations become less efficient
OOM termination	Operating system kills the database process

Understand the difference between:
- PostgreSQL shared_buffers.
- work_mem.
- maintenance_work_mem.
- Operating system page cache.
- MongoDB WiredTiger cache.
- Redis memory limits and eviction policies.
8. Schema and migration issues
These are particularly common during deployments.
Issue	What happens
Breaking schema changes	Old application versions stop working
Long-running migrations	Deployment takes too long
Migration lock contention	Schema changes block application queries
Missing rollback strategy	Failed deployments become difficult to recover
Incorrect data types	Data conversion fails or loses precision
Constraint violations	Existing records violate new constraints
Migration race conditions	Multiple instances execute migrations simultaneously
Missing indexes after deployment	Newly introduced queries perform poorly
Large table migration	Database experiences heavy I/O and locking
Backfill overload	Data migration impacts live traffic
Application/schema incompatibility	Different application versions expect different schemas

Important concept: Expand and Contract migration

Instead of immediately removing a column:
1. Add the new column.
2. Deploy code that supports both columns.
3. Backfill existing data.
4. Switch reads and writes to the new column.
5. Remove the old column in a later deployment.
This enables safer rolling deployments.
9. Data integrity issues
Issue	What happens
Duplicate records	Same business entity is inserted multiple times
Missing records	Expected records are never persisted
Orphan records	Foreign-key relationships are broken
Invalid references	Records point to nonexistent entities
Incorrect constraints	Database allows invalid business data
Incorrect defaults	Fields receive unexpected values
NULL handling bugs	Application interprets NULL incorrectly
Precision loss	Decimal values lose accuracy
Timezone inconsistencies	Timestamps are stored or interpreted incorrectly
Incorrect unique constraints	Duplicate business entities become possible
Data corruption	Stored data becomes unreadable or incorrect
Inconsistent denormalized data	Multiple representations of the same data disagree

For financial systems, understand why floating-point numbers should generally not be used for monetary values.

Use appropriate decimal/numeric types or integer minor units.
10. Caching-related database issues
High priority
Particularly important when using Redis alongside PostgreSQL or MongoDB.
Issue	What happens
Cache stampede	Many requests simultaneously fetch the same missing key
Cache penetration	Repeated requests for nonexistent data hit the database
Cache avalanche	Many cache entries expire around the same time
Stale cache	Cache contains outdated values
Cache invalidation failure	Database updates but cache isn't updated
Hot keys	One Redis key receives excessive traffic
Cache memory exhaustion	Redis reaches its configured memory limit
Incorrect TTL	Data expires too early or remains too long
Cache/database inconsistency	Different systems return different values
Thundering herd	Multiple requests regenerate the same cached data
Cache poisoning	Incorrect data gets stored in cache
Redis connection exhaustion	Application cannot acquire Redis connections

Know these caching strategies:
- Cache-aside.
- Read-through.
- Write-through.
- Write-behind.
- Write-around.
11. Backup and disaster recovery issues
Issue	What happens
Backup failure	Database backups aren't generated
Corrupted backups	Backup exists but cannot be restored
Incomplete backups	Some required data is missing
Backup retention failure	Old backups aren't removed
Restore failure	Recovery procedure doesn't work
Excessive recovery time	Database takes too long to recover
Missing WAL archives	Point-in-time recovery becomes impossible
Incorrect backup frequency	Excessive potential data loss
Backup resource contention	Backup activity impacts live traffic
Region failure	Primary database infrastructure becomes unavailable

Understand:
- Full backups.
- Incremental backups.
- Differential backups.
- Point-in-time recovery (PITR).
- RPO (Recovery Point Objective).
- RTO (Recovery Time Objective).
12. MongoDB-specific production issues
Since MongoDB is part of your backend stack, prepare these separately.
Issue	Explanation
Working set exceeds RAM	Frequent disk reads
WiredTiger cache pressure	Cache eviction and performance degradation
Chunk imbalance	Uneven distribution of data across shards
Poor shard key	Uneven traffic or data distribution
Hot shard	One shard receives disproportionate traffic
Jumbo chunks	Chunks cannot be split/migrated normally
Balancer overhead	Data movement impacts cluster performance
Large BSON documents	Document size and processing overhead
Unbounded arrays	Documents grow excessively
Collection scans	Queries examine too many documents
Aggregation memory limits	Aggregation exceeds available resources
Connection pool exhaustion	Application cannot obtain connections
Change stream lag	Consumers fall behind changes
Replica set election	Temporary interruption during primary election
Write concern timeout	Requested replication acknowledgement isn't received in time
Excessive document contention	Concurrent updates compete on the same document

13. PostgreSQL-specific production issues
Issue	Explanation
Autovacuum not keeping up	Dead tuples accumulate
Table bloat	Unused space increases
Index bloat	Index storage becomes inefficient
Transaction ID wraparound	Risk of transaction ID exhaustion
Long-running transactions	Prevent cleanup of old row versions
Replication slot retention	WAL accumulates
Checkpoint spikes	I/O spikes during checkpoints
Too many connections	Backend process overhead increases
Lock queue buildup	Transactions wait for locks
Slow VACUUM	Cleanup takes too long
Prepared transaction buildup	Unresolved two-phase transactions
Sequence exhaustion	Integer sequence reaches its limit
WAL archive failure	Recovery capability is affected
Query plan regression	Statistics or data distribution changes produce slower plans
Autovacuum freeze issues	Old transaction IDs aren't frozen in time

14. Redis-specific production issues
Issue	Explanation
Memory exhaustion	Redis reaches memory limit
Eviction storms	Frequently accessed keys are evicted
Big keys	Large values make operations expensive
Hot keys	Traffic concentrates on a few keys
Slow commands	Expensive commands block the Redis event loop
Persistence failures	RDB or AOF persistence fails
AOF rewrite overhead	Background rewriting consumes resources
Replication lag	Replica falls behind
Failover issues	Redis Sentinel or Cluster cannot recover correctly
Split-brain scenarios	Temporary conflicting primary states
TTL synchronization	Large groups of keys expire together
Client buffer growth	Slow consumers cause memory accumulation
Pub/Sub message loss	Disconnected subscribers miss messages
Cluster slot imbalance	Redis Cluster workload is distributed unevenly

15. Network and infrastructure issues
Issue	What happens
Network partition	Application cannot reach database
DNS resolution failure	Database hostname cannot be resolved
TLS certificate expiration	Secure connections fail
Firewall misconfiguration	Database connections are blocked
Packet loss	Queries experience retries and latency
Network latency	Remote database operations become slower
Cloud storage outage	Database storage becomes inaccessible
Availability zone failure	Database infrastructure becomes unavailable
CPU throttling	Database receives less CPU than expected
Kubernetes pod eviction	Database or supporting infrastructure is terminated
Incorrect resource limits	Database gets killed due to container limits

16. Application-level database mistakes
These are often overlooked because the database itself might be healthy.
Issue	What happens
Missing query timeout	Requests wait indefinitely
Missing context propagation	Cancelled requests continue database work
Retrying non-idempotent writes	Duplicate records or payments
Incorrect retry strategy	Retry storms amplify outages
No circuit breaker	Database failures cascade into application failures
Excessive query frequency	Application overloads database
Unbounded result retrieval	Large datasets consume application memory
Missing pagination	APIs return huge responses
Incorrect ORM usage	Unexpected queries and excessive database access
Incorrect transaction handling	Connections or locks remain occupied
Swallowed database errors	Data loss or silent failures
Incorrect consistency assumptions	Application reads stale or incomplete data
Missing graceful shutdown	In-flight database operations are interrupted


17. Production incident scenarios you should be able to debug
Knowing definitions isn't enough. In interviews, you will often be given symptoms and expected to identify possible causes.

Here are 15 realistic scenarios.
#	Production symptom	Possible investigation areas
1	API latency suddenly increases	Slow queries, locks, I/O
2	Database CPU reaches 100%	Query plans, concurrency, scans
3	API returns connection timeout	Pool exhaustion, network
4	Database disk reaches 95%	WAL, logs, bloat
5	Reads return stale data	Replication lag, cache
6	Duplicate transactions appear	Retries, idempotency
7	Writes start failing	Disk, constraints, primary failure
8	Database crashes periodically	OOM, resource exhaustion
9	One endpoint is slow	N+1, missing indexes, query plan
10	All endpoints become slow	Database-wide contention
11	Deadlocks increase suddenly	Lock ordering, transaction duration
12	Memory usage keeps increasing	Cache, queries, connection count
13	Deployment causes downtime	Migration locks, schema incompatibility
14	Replica lag increases	Write volume, network, replication
15	Redis is healthy but DB CPU spikes	Cache misses, expiration storms

18. What should you monitor in production?
Understanding observability is as important as understanding database internals.
Category	Metrics
Performance	Query latency p50, p95, p99
Connections	Active, idle, waiting connections
CPU	Database CPU utilization
Memory	Cache hit ratio, memory utilization
Storage	Disk utilization, IOPS, latency
Locks	Lock waits, deadlocks
Transactions	Active transactions, transaction duration
Replication	Replication lag
PostgreSQL	WAL generation, dead tuples, autovacuum
MongoDB	WiredTiger cache, replication lag, operation latency
Redis	Memory, hit rate, evictions, slow commands
Application	Query errors, timeout rate, pool wait time

Some tools worth understanding:
- PostgreSQL: pg_stat_activity, pg_stat_statements, EXPLAIN ANALYZE.
- MongoDB: explain(), profiler, serverStatus.
- Redis: INFO, SLOWLOG, LATENCY DOCTOR.
- General: Prometheus, Grafana, OpenTelemetry.