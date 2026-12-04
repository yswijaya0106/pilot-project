-- Data sintetis untuk load test webhook TC-003-21 (AC-003-14): 3.000 order PENDING_PAYMENT, masing-masing 1 × produk LT-*
-- seharga 1.000, dengan pembayaran PENDING. Hanya untuk dev/test; jalankan sekali pada database load test yang baru,
-- setelah loadtest/seed.sql. provider_ref = "fp_lt" + 19 digit nomor urut (22 karakter setelah "fp_"), sehingga k6
-- menghitung referensi dari nomor iterasi. Data pelanggan sintetis sama dengan checkout.js (dipindai di log oleh CI).
CREATE TEMP TABLE lt AS
SELECT n, p.id AS product_id, gen_random_uuid() AS cart_id, gen_random_uuid() AS order_id
FROM generate_series(0, 2999) AS n
JOIN (SELECT id, row_number() OVER (ORDER BY sku) - 1 AS rn FROM products WHERE sku LIKE 'LT-%') AS p ON p.rn = n % 1000;

INSERT INTO carts (id, token_hash, status) SELECT cart_id, sha256(cart_id::text::bytea), 'CHECKED_OUT' FROM lt;
INSERT INTO orders (id, cart_id, total_amount, customer_name, customer_email, customer_phone, shipping_address, expires_at)
SELECT order_id, cart_id, 1000, 'Pelanggan Uji', 'uji@example.test', '+6281200000099', 'Jl. Uji Beban No. 1, Jakarta',
       now() + interval '1 hour'
FROM lt;
INSERT INTO order_items (order_id, product_id, sku, name, unit_price, quantity)
SELECT order_id, product_id, 'LT-PAY', 'Produk uji', 1000, 1 FROM lt;
INSERT INTO order_status_history (order_id, from_status, to_status, reason)
SELECT order_id, NULL, 'PENDING_PAYMENT', 'checkout' FROM lt;
INSERT INTO payments (order_id, provider_ref, amount, status)
SELECT order_id, 'fp_lt' || lpad(n::text, 19, '0'), 1000, 'PENDING' FROM lt;
UPDATE stock s SET reserved = s.reserved + c.qty
FROM (SELECT product_id, count(*) AS qty FROM lt GROUP BY product_id) AS c
WHERE s.product_id = c.product_id;

ANALYZE orders;
ANALYZE payments;
ANALYZE stock;
