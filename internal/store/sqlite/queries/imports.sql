-- name: InsertImportBatch :one
INSERT INTO import_batches (id, connector, source, source_sha256, imported_at)
VALUES (
    max(
        (SELECT COALESCE(max(b.id), 0) FROM import_batches AS b),
        (SELECT COALESCE(max(f.last_id), 0) FROM import_batch_floor AS f)
    ) + 1,
    @connector, @source, @source_sha256, @imported_at
)
RETURNING *;

-- name: RaiseImportBatchFloor :exec
INSERT INTO import_batch_floor (id, last_id)
VALUES (1, @last_id)
ON CONFLICT (id) DO UPDATE SET last_id = max(last_id, excluded.last_id);

-- name: GetImportBatch :one
SELECT *
FROM import_batches
WHERE id = @id;

-- name: ImportBatchBySHA256 :one
SELECT *
FROM import_batches
WHERE source_sha256 = @source_sha256
ORDER BY imported_at DESC, id DESC
LIMIT 1;

-- name: ListImportBatches :many
SELECT *
FROM import_batches
ORDER BY imported_at DESC, id DESC;

-- name: DeleteImportBatch :execrows
DELETE FROM import_batches
WHERE id = @id;

-- name: GetConnectorAccountRef :one
SELECT account_id
FROM connector_account_refs
WHERE connector = @connector
    AND ref = @ref;

-- name: UpsertConnectorAccountRef :exec
INSERT INTO connector_account_refs (connector, ref, account_id)
VALUES (@connector, @ref, @account_id)
ON CONFLICT (connector, ref) DO UPDATE SET
    account_id = excluded.account_id,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now');

-- name: GetPendingConnectorRefAccount :one
SELECT a.id
FROM connector_ref_pending p
JOIN accounts a ON a.name = p.account_name
WHERE p.connector = @connector
    AND p.ref = @ref;

-- name: DeletePendingConnectorRef :exec
DELETE FROM connector_ref_pending
WHERE connector = @connector
    AND ref = @ref;
