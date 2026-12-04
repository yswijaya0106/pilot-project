-- 0003: respons idempotency disimpan sebagai byte apa adanya. jsonb menyusun ulang key dan spasi sehingga
-- replay tidak identik dengan respons pertama (AC-002-9; ditemukan TC-002-18 saat implementasi T3).
ALTER TABLE idempotency_keys
    ALTER COLUMN response_body TYPE bytea USING convert_to(response_body::text, 'UTF8');
