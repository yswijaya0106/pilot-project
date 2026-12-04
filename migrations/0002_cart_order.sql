-- 0002: keranjang & checkout (spec 002, plan 002). Aditif: tidak mengubah tabel 0001.

CREATE TABLE carts (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32), -- SHA-256 token; token tidak disimpan
    status     text        NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'CHECKED_OUT')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cart_items (
    cart_id    uuid    NOT NULL REFERENCES carts (id) ON DELETE CASCADE,
    product_id uuid    NOT NULL REFERENCES products (id),
    quantity   integer NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    PRIMARY KEY (cart_id, product_id)
);

-- Data pribadi pelanggan (klasifikasi data plan 002): tidak pernah di log; retensi 2 tahun setelah order selesai.
CREATE TABLE orders (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    cart_id          uuid        NOT NULL UNIQUE REFERENCES carts (id),
    status           text        NOT NULL DEFAULT 'PENDING_PAYMENT'
                                 CHECK (status IN ('PENDING_PAYMENT', 'PAID', 'EXPIRED', 'CANCELLED')),
    total_amount     bigint      NOT NULL CHECK (total_amount >= 0),
    currency         char(3)     NOT NULL DEFAULT 'IDR' CHECK (currency = 'IDR'),
    customer_name    text        NOT NULL CHECK (length(customer_name) BETWEEN 1 AND 100),
    customer_email   text        NOT NULL CHECK (length(customer_email) BETWEEN 3 AND 254),
    customer_phone   text        NOT NULL CHECK (customer_phone ~ '^(\+62|0)[0-9]{8,12}$'),
    shipping_address text        NOT NULL CHECK (length(shipping_address) BETWEEN 10 AND 500),
    expires_at       timestamptz NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now()
);

-- Snapshot harga dan nama saat checkout (REQ-002-5).
CREATE TABLE order_items (
    order_id   uuid    NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id uuid    NOT NULL REFERENCES products (id),
    sku        text    NOT NULL,
    name       text    NOT NULL,
    unit_price bigint  NOT NULL CHECK (unit_price >= 0),
    quantity   integer NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    PRIMARY KEY (order_id, product_id)
);

CREATE TABLE order_status_history (
    id          bigserial   PRIMARY KEY,
    order_id    uuid        NOT NULL REFERENCES orders (id),
    from_status text,
    to_status   text        NOT NULL,
    reason      text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX order_status_history_order_idx ON order_status_history (order_id, id);

-- Append-only (AC-002-13): ditegakkan trigger agar berlaku untuk role apa pun, termasuk pemilik tabel.
CREATE FUNCTION reject_history_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'order_status_history bersifat append-only (% ditolak)', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
CREATE TRIGGER order_status_history_append_only
    BEFORE UPDATE OR DELETE ON order_status_history
    FOR EACH ROW EXECUTE FUNCTION reject_history_change();

-- Idempotency key per keranjang (REQ-002-6). Respons tersimpan tanpa data pribadi.
CREATE TABLE idempotency_keys (
    cart_id         uuid        NOT NULL REFERENCES carts (id) ON DELETE CASCADE,
    key             text        NOT NULL CHECK (key ~ '^[A-Za-z0-9_-]{8,64}$'),
    request_hash    bytea       NOT NULL CHECK (length(request_hash) = 32),
    status          text        NOT NULL CHECK (status IN ('IN_PROGRESS', 'COMPLETED')),
    response_status integer,
    response_body   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (cart_id, key)
);
