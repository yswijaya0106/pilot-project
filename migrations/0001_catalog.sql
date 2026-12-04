-- 0001: katalog & stok (spec 001, plan 001).
-- Stok di tabel terpisah agar penguncian baris stok saat reservasi (fitur 002) tidak mengunci baris produk.

CREATE TABLE products (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    sku          text        NOT NULL UNIQUE CHECK (length(sku) BETWEEN 1 AND 64),
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    description  text        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    price_amount bigint      NOT NULL CHECK (price_amount >= 0),
    currency     char(3)     NOT NULL DEFAULT 'IDR' CHECK (currency = 'IDR'),
    active       boolean     NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Daftar produk aktif terbaru dulu dengan paginasi keyset (REQ-001-1).
CREATE INDEX products_active_created_idx ON products (created_at DESC, id DESC) WHERE active;

CREATE TABLE stock (
    product_id uuid        PRIMARY KEY REFERENCES products (id) ON DELETE CASCADE,
    on_hand    integer     NOT NULL CHECK (on_hand >= 0),
    reserved   integer     NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_reserved_within_on_hand CHECK (reserved <= on_hand)
);
