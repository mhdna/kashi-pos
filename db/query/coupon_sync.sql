-- name: GetCouponTypeByCentralID :one
SELECT * FROM coupon_types WHERE central_id = ?;

-- name: UpsertCouponTypeByCentralID :one
INSERT INTO coupon_types (central_id, name, value_cents, currency_code, is_active, reference_only, calculate_on_checkout, code_optional)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(central_id) WHERE central_id IS NOT NULL DO UPDATE SET
    name = excluded.name,
    value_cents = excluded.value_cents,
    currency_code = excluded.currency_code,
    is_active = excluded.is_active,
    reference_only = excluded.reference_only,
    calculate_on_checkout = excluded.calculate_on_checkout,
    code_optional = excluded.code_optional
RETURNING *;

-- name: UpsertSyncedCoupon :exec
-- The caller (applySyncedCoupon) checks redeemed_invoice_id first and
-- skips calling this at all for a coupon this till already redeemed
-- itself -- nothing central reports should walk that back. discount_type/
-- reason are left NULL on a fresh insert, same as any other
-- centrally-authored coupon (see the coupons table's own comment).
INSERT INTO coupons (code, status, type_id, value_cents, valid_until)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(code) DO UPDATE SET
    status = excluded.status,
    type_id = excluded.type_id,
    value_cents = excluded.value_cents,
    valid_until = excluded.valid_until;

-- name: UpsertSyncedBranch :exec
INSERT INTO synced_branches (code, name, is_active)
VALUES (?, ?, ?)
ON CONFLICT(code) DO UPDATE SET name = excluded.name, is_active = excluded.is_active;

-- name: ListSyncedBranches :many
SELECT * FROM synced_branches WHERE is_active = 1 ORDER BY name;

-- name: CreateTransferRequest :one
INSERT INTO transfer_requests (client_ref, to_branch_code, note)
VALUES (?, ?, ?) RETURNING *;

-- name: CreateTransferRequestItem :one
INSERT INTO transfer_request_items (transfer_request_id, barcode, product_uid, quantity)
VALUES (?, ?, ?, ?) RETURNING *;

-- name: GetTransferRequestByClientRef :one
SELECT * FROM transfer_requests WHERE client_ref = ?;

-- name: ListTransferRequestItems :many
SELECT * FROM transfer_request_items WHERE transfer_request_id = ?;

-- name: ListOutgoingTransferRequests :many
SELECT * FROM transfer_requests WHERE direction = 'outgoing' ORDER BY created_at DESC;

-- name: ListIncomingTransferRequests :many
SELECT * FROM transfer_requests WHERE direction = 'incoming' ORDER BY created_at DESC;

-- name: SetTransferRequestStatus :exec
-- Applied from the transfer_requests down-sync: central's status is
-- authoritative the moment it's synced (see approveTransfer/
-- notifyBranchTransferDecision in the central repo).
UPDATE transfer_requests SET status = ?, updated_at = datetime('now') WHERE client_ref = ?;

-- name: GetTransferRequestByCentralID :one
SELECT * FROM transfer_requests WHERE central_id = ?;

-- name: UpsertIncomingTransferRequest :one
-- Incoming transfers sync whole, like a price list -- see
-- applySyncedIncomingTransfer. client_ref has no meaning for a transfer
-- this till never created; a synthetic placeholder just satisfies the
-- column's NOT NULL UNIQUE (it's never read back by ref for these rows,
-- only by central_id).
INSERT INTO transfer_requests (client_ref, to_branch_code, note, status, direction, central_id, sender_branch_name)
VALUES (
    'incoming-' || sqlc.arg(central_id), '', sqlc.arg(note), sqlc.arg(status), 'incoming',
    sqlc.arg(central_id), sqlc.arg(sender_branch_name)
)
ON CONFLICT(central_id) WHERE central_id IS NOT NULL DO UPDATE SET
    note = excluded.note,
    status = excluded.status,
    sender_branch_name = excluded.sender_branch_name,
    updated_at = datetime('now')
RETURNING *;

-- name: DeleteTransferRequestItems :exec
DELETE FROM transfer_request_items WHERE transfer_request_id = ?;

-- name: SetTransferRequestItemReceivedQuantity :exec
UPDATE transfer_request_items SET received_quantity = ? WHERE id = ?;

-- ---------------------------------------------------------------------------
-- Cross-branch stock visibility -- a pure mirror, upserted whole by
-- (branch_code, variant_uid) from central's branch_stock feed. Search joins
-- against the local products table (matched by uid) for a display name;
-- a stock row for a variant this till hasn't itself pulled down yet still
-- shows (barcode only) rather than being hidden.
-- ---------------------------------------------------------------------------

-- name: UpsertBranchStock :exec
INSERT INTO branch_stock (branch_code, variant_uid, barcode, quantity, price_cents, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(branch_code, variant_uid) DO UPDATE SET
    barcode = excluded.barcode,
    quantity = excluded.quantity,
    price_cents = excluded.price_cents,
    updated_at = excluded.updated_at;

-- name: SearchBranchStock :many
SELECT
    bs.branch_code, bs.variant_uid, bs.barcode, bs.quantity, bs.price_cents,
    COALESCE(p.name, '') AS product_name,
    COALESCE(p.code, '') AS product_code
FROM branch_stock bs
LEFT JOIN products p ON p.uid = bs.variant_uid
WHERE trim(sqlc.arg(search)) = ''
   OR bs.barcode LIKE '%' || sqlc.arg(search) || '%'
   OR p.name LIKE '%' || sqlc.arg(search) || '%' COLLATE NOCASE
   OR p.code LIKE '%' || sqlc.arg(search) || '%' COLLATE NOCASE
ORDER BY p.name, bs.barcode
LIMIT 200;

-- name: GetBranchStockRow :one
SELECT * FROM branch_stock WHERE branch_code = ? AND variant_uid = ?;

-- name: CountBranchStockRows :one
SELECT COUNT(*) FROM branch_stock WHERE branch_code = ?;

-- name: SumProductSoldNotOnCentral :one
-- Units of one product this till sold that central's stock figure (fetched
-- as of `as_of`) doesn't reflect yet: sales still queued, rejected, or
-- delivered after as_of.
SELECT COALESCE(SUM(ip.quantity), 0)
FROM invoice_products ip
JOIN sales_invoices s ON s.invoice_id = ip.invoice_id
JOIN invoice_client_refs r ON r.invoice_id = ip.invoice_id
JOIN sync_outbox o ON o.client_ref = r.client_ref
WHERE ip.product_id = sqlc.arg(product_id)
  AND (o.status != 'synced' OR o.synced_at > sqlc.arg(as_of));

-- name: ListBranchStockForProducts :many
-- Other branches' stock for one page of the Inventory list, keyed back to
-- the local product row.
SELECT p.id AS product_id, bs.branch_code, bs.quantity, bs.price_cents
FROM branch_stock bs
JOIN products p ON p.uid = bs.variant_uid
WHERE p.id IN (sqlc.slice('product_ids'))
ORDER BY bs.branch_code;

-- name: ListCheckoutCouponTypes :many
-- The coupon types the checkout's Coupon dialog offers: only active ones
-- central sent down. Types made on the till itself (central_id NULL) are
-- never offered, so central decides which coupons every till takes.
SELECT * FROM coupon_types
WHERE central_id IS NOT NULL AND is_active = 1
ORDER BY name;
