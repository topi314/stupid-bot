-- name: CreateCounter :one
INSERT INTO counters DEFAULT VALUES
RETURNING id;

-- name: IncrementCounter :one
UPDATE counters
SET count = count + 1
WHERE id = $1
RETURNING count;

-- name: ListTopCounters :many
SELECT *
FROM counters
ORDER BY count DESC, id
LIMIT $1;

-- name: CounterStats :one
SELECT count(*)::BIGINT              AS counters,
       coalesce(sum(count), 0)::BIGINT AS clicks
FROM counters;
