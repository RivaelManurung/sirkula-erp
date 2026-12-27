-- +goose Up

-- B-11: Simpan alokasi batch/serial pada baris retur penjualan agar konsisten dari draft hingga posting.
CREATE TABLE IF NOT EXISTS sales_return_line_allocation (
    id text PRIMARY KEY,
    sales_return_line_id text NOT NULL REFERENCES sales_return_line(id) ON DELETE CASCADE,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    batch_no text,
    serial_id text REFERENCES serial(id) ON DELETE RESTRICT,
    serial_no text,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_sales_return_line_alloc_line ON sales_return_line_allocation (sales_return_line_id);

-- +goose Down
DROP TABLE IF EXISTS sales_return_line_allocation;
