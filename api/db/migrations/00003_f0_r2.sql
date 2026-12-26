-- +goose Up
-- +goose StatementBegin
CREATE UNIQUE INDEX IF NOT EXISTS idx_branch_doc_series_lower ON branch (lower(doc_series));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_branch_doc_series_lower;
-- +goose StatementEnd
