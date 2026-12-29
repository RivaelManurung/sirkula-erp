-- +goose Up
-- Kotak tanda tangan per template cetak: satu baris "Jabatan | Nama", boleh memakai kolom isian.
ALTER TABLE print_template ADD COLUMN IF NOT EXISTS signers TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE print_template DROP COLUMN signers;
