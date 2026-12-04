-- Data sintetis untuk load test TC-001-13: 1.000 produk aktif dengan stok. Hanya untuk dev/test.
-- Idempoten: produk dengan SKU LT-* dihapus dulu.
DELETE FROM products WHERE sku LIKE 'LT-%';

INSERT INTO products (sku, name, description, price_amount, created_at)
SELECT 'LT-' || lpad(g::text, 4, '0'),
       'Produk uji ' || g,
       'Data sintetis load test',
       10000 + g * 100,
       timestamptz '2026-12-01' + g * interval '1 minute'
FROM generate_series(1, 1000) AS g;

INSERT INTO stock (product_id, on_hand, reserved)
SELECT id, 50, (random() * 10)::int FROM products WHERE sku LIKE 'LT-%';

ANALYZE products;
ANALYZE stock;
