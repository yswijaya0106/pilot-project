-- Data sintetis untuk load test keluhan TC-004-23 dan TC-004-31 (AC-004-13): 1.620 order, satu keluhan per order.
-- Nomor 0–1.199: beban kirim 20/detik × 60 s; 1.200–1.319: klasifikasi 2/detik × 60 s; 1.320–1.619: 300 sekaligus.
-- Hanya untuk dev/test; jalankan setelah loadtest/seed.sql. ID order dan token keranjang deterministik dari nomor urut
-- agar k6 menghitungnya dari nomor iterasi: order 00000000-0000-4000-8000-<12 digit>, token "ltc" + 8 digit.
-- Data pelanggan sintetis sama dengan seed-payments.sql (dipindai di log oleh CI).
CREATE TEMP TABLE ltc AS
SELECT n, p.id AS product_id, gen_random_uuid() AS cart_id,
       ('00000000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid AS order_id,
       'ltc' || lpad(n::text, 8, '0') AS token
FROM generate_series(0, 1619) AS n
JOIN (SELECT id, row_number() OVER (ORDER BY sku) - 1 AS rn FROM products WHERE sku LIKE 'LT-%') AS p ON p.rn = n % 1000;

INSERT INTO carts (id, token_hash, status) SELECT cart_id, sha256(convert_to(token, 'UTF8')), 'CHECKED_OUT' FROM ltc;
INSERT INTO orders (id, cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
SELECT order_id, cart_id, 1000, 'Pelanggan Uji', 'uji@example.test', '+6281200000099', 'Jl. Uji Beban No. 1, Jakarta',
       now() + interval '1 hour'
FROM ltc;
INSERT INTO order_items (order_id, product_id, sku, name, unit_price, quantity)
SELECT order_id, product_id, 'LT-CMP', 'Produk uji', 1000, 1 FROM ltc;
INSERT INTO order_status_history (order_id, from_status, to_status, reason)
SELECT order_id, NULL, 'PENDING_PAYMENT', 'checkout' FROM ltc;

ANALYZE orders;
ANALYZE carts;
