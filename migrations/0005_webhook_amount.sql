-- Spec 003 (review security T3): jumlah & mata uang yang benar-benar dibayar menurut event webhook, agar CS bisa
-- mengembalikan dana untuk MISMATCH/PAID_LATE (AC-003-5, -8). Aditif; kolom boleh NULL untuk baris lama.
ALTER TABLE webhook_events
    ADD COLUMN amount   bigint  CHECK (amount >= 0),
    ADD COLUMN currency char(3);
