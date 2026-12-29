-- +goose Up

-- Kode pajak yang dikenakan kasir pada setiap barang. Kosong berarti kasir tidak memungut pajak.
ALTER TABLE company ADD COLUMN IF NOT EXISTS pos_tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT;

-- +goose Down

ALTER TABLE company DROP COLUMN IF EXISTS pos_tax_code_id;
