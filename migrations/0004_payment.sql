-- 0004: pembayaran (spec 003, plan 003). Aditif.

CREATE TABLE payments (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id     uuid        NOT NULL REFERENCES orders (id),
    provider_ref text        NOT NULL UNIQUE CHECK (length(provider_ref) BETWEEN 4 AND 100),
    amount       bigint      NOT NULL CHECK (amount >= 0),
    currency     char(3)     NOT NULL DEFAULT 'IDR' CHECK (currency = 'IDR'),
    status       text        NOT NULL DEFAULT 'PENDING'
                             CHECK (status IN ('PENDING', 'PAID', 'FAILED', 'EXPIRED', 'MISMATCH', 'PAID_LATE')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
-- Satu pembayaran aktif (PENDING atau PAID) per order (REQ-003-1).
CREATE UNIQUE INDEX payments_one_active_per_order ON payments (order_id) WHERE status IN ('PENDING', 'PAID');

-- Event webhook yang tanda tangannya valid (tanpa body mentah). Yang gagal verifikasi hanya dicatat di log.
CREATE TABLE webhook_events (
    event_id     text        PRIMARY KEY CHECK (length(event_id) BETWEEN 1 AND 100),
    provider_ref text,
    event_status text,
    result       text        NOT NULL
                             CHECK (result IN ('PROCESSED', 'UNKNOWN_REFERENCE', 'MISMATCH', 'PAID_LATE', 'IGNORED')),
    reason       text,
    received_at  timestamptz NOT NULL DEFAULT now()
);

-- Job kedaluwarsa (ADR 0003) dan pembersihan idempotency (REQ-003-8).
CREATE INDEX orders_pending_expires_idx ON orders (expires_at) WHERE status = 'PENDING_PAYMENT';
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);
-- Key COMPLETED selalu punya respons tersimpan, sehingga replay tidak ambigu (review security T2).
ALTER TABLE idempotency_keys ADD CONSTRAINT idempotency_keys_completed_has_body
    CHECK (status <> 'COMPLETED' OR response_body IS NOT NULL);
