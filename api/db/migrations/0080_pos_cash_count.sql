-- +goose Up

-- Rincian pecahan uang fisik saat sesi kasir ditutup, untuk laporan penutupan.
ALTER TABLE pos_session ADD COLUMN IF NOT EXISTS cash_count jsonb;

-- +goose Down

ALTER TABLE pos_session DROP COLUMN IF EXISTS cash_count;
