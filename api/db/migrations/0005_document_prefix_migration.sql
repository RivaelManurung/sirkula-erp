-- +goose Up
-- Counter lama memakai nama tipe dokumen sebagai awalan (mis. PURCHASE_ORDER). Ganti dengan kode pendek;
-- nomor yang sudah terbit tidak berubah dan urutannya berlanjut. Awalan yang sudah diatur admin dibiarkan.
UPDATE doc_counter AS c SET prefix = m.code, updated_at = c.updated_at
FROM (VALUES
    ('PURCHASE_REQUEST', 'PR'), ('PURCHASE_ORDER', 'PO'), ('GOODS_RECEIPT', 'GR'), ('VENDOR_BILL', 'VB'),
    ('PAYMENT', 'PAY'), ('PURCHASE_RETURN', 'PRT'), ('DEBIT_NOTE', 'DNP'), ('TRANSFER_REQUEST', 'TRQ'),
    ('CASH_TRANSFER', 'CTF'), ('CASH_TRANSACTION', 'CTX'), ('STOCK_OPENING', 'SOP'), ('STOCK_ADJUSTMENT', 'ADJ'),
    ('STOCK_VALUE_ADJUSTMENT', 'SVA'), ('STOCK_TRANSFER', 'TRF'), ('STOCK_COUNT', 'OPN'), ('STOCK_DISPOSAL', 'DSP'),
    ('KASBON', 'KSB'), ('PAYROLL', 'PRL'), ('pick_list', 'PL'), ('repack', 'RPK'), ('shipment', 'SHP')
) AS m(doc_type, code)
WHERE c.doc_type = m.doc_type AND c.prefix = upper(m.doc_type);

-- +goose Down
SELECT 1;
