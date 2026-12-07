-- Spec 004 (ADR 0004): keluhan pelanggan + klasifikasi LLM asinkron dengan sewa. Aditif.
CREATE TABLE complaints (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id        uuid        NOT NULL REFERENCES orders (id),
    -- Teks setelah deret angka ≥ 12 digit disamarkan (REQ-004-4); data pribadi, tidak pernah di log.
    message         text        NOT NULL CHECK (length(message) BETWEEN 10 AND 2000),
    status          text        NOT NULL DEFAULT 'RECEIVED' CHECK (status IN ('RECEIVED', 'CLASSIFIED', 'PERLU_TRIASE')),
    category        text        CHECK (category IN ('PEMBAYARAN', 'PENGIRIMAN', 'PRODUK_RUSAK', 'SALAH_ITEM',
                                                    'PENGEMBALIAN_DANA', 'AKUN_DATA', 'LAINNYA')),
    priority        text        CHECK (priority IN ('TINGGI', 'NORMAL')),
    confidence      numeric(3,2) CHECK (confidence BETWEEN 0 AND 1),
    summary         text        CHECK (length(summary) BETWEEN 1 AND 200),
    triage_reason   text        CHECK (triage_reason IN ('LOW_CONFIDENCE', 'INVALID_OUTPUT', 'PII_IN_OUTPUT', 'PROVIDER_FAILED')),
    attempts        integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    lease_token     uuid,
    lease_until     timestamptz,
    model           text,
    prompt_version  text,
    trace_id        text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    -- Hasil klasifikasi ada jika dan hanya jika CLASSIFIED; alasan triase jika dan hanya jika PERLU_TRIASE (AC-004-5:
    -- tidak ada kategori/ringkasan tersimpan untuk keluhan triase). Sewa selalu berpasangan (review security T1, P4).
    CONSTRAINT complaints_result_iff_classified CHECK (
        (status = 'CLASSIFIED') = (category IS NOT NULL) AND (status = 'CLASSIFIED') = (priority IS NOT NULL) AND
        (status = 'CLASSIFIED') = (confidence IS NOT NULL) AND (status = 'CLASSIFIED') = (summary IS NOT NULL)),
    CONSTRAINT complaints_reason_iff_triage CHECK ((status = 'PERLU_TRIASE') = (triage_reason IS NOT NULL)),
    CONSTRAINT complaints_lease_pair CHECK ((lease_token IS NULL) = (lease_until IS NULL))
);
-- Worker: keluhan yang menunggu klasifikasi (ADR 0004).
CREATE INDEX complaints_pending_idx ON complaints (next_attempt_at) WHERE status = 'RECEIVED';
-- Batas 5 keluhan per order per 24 jam (REQ-004-9).
CREATE INDEX complaints_order_created_idx ON complaints (order_id, created_at);

CREATE TABLE complaint_status_history (
    id           bigserial   PRIMARY KEY,
    complaint_id uuid        NOT NULL REFERENCES complaints (id),
    from_status  text,
    to_status    text        NOT NULL,
    reason       text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX complaint_status_history_complaint_idx ON complaint_status_history (complaint_id);
CREATE TRIGGER complaint_status_history_append_only
    BEFORE UPDATE OR DELETE ON complaint_status_history
    FOR EACH ROW EXECUTE FUNCTION reject_history_change();
