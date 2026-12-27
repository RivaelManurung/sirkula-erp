-- +goose Up
-- PO-30: tanggal dibutuhkan pada header dan baris purchase order.
ALTER TABLE purchase_order ADD COLUMN IF NOT EXISTS needed_date date;
ALTER TABLE purchase_order_line ADD COLUMN IF NOT EXISTS needed_date date;

-- PO-32: nomor dan tanggal konfirmasi pemasok (dapat diisi setelah diajukan).
ALTER TABLE purchase_order ADD COLUMN IF NOT EXISTS vendor_confirmation_no text;
ALTER TABLE purchase_order ADD COLUMN IF NOT EXISTS vendor_confirmation_date date;

-- +goose Down
SELECT 1;
