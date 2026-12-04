// TC-002-30 (AC-002-15): 50 checkout/detik selama 60 detik. Setiap iterasi = alur pelanggan penuh:
// buat keranjang → isi 1–3 produk → checkout dengan idempotency key unik. /readyz dipantau tiap detik
// selama beban (review keamanan T3, saran 3: pool habis menjatuhkan readiness).
// Jalankan: BASE_URL=http://127.0.0.1:8080 k6 run loadtest/checkout.js  (setelah loadtest/seed.sql)
import http from 'k6/http';
import { check, fail } from 'k6';

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:8080';
const DURATION = __ENV.DURATION || '60s';
const BODY = JSON.stringify({
  customer: { name: 'Pelanggan Uji', email: 'uji@example.test', phone: '+6281200000099' },
  shipping_address: 'Jl. Uji Beban No. 1, Jakarta',
});

export const options = {
  scenarios: {
    checkout: {
      executor: 'constant-arrival-rate',
      exec: 'checkout',
      rate: Number(__ENV.RATE || 50),
      timeUnit: '1s',
      duration: DURATION,
      preAllocatedVUs: 50,
      maxVUs: 200,
    },
    readiness: {
      executor: 'constant-arrival-rate',
      exec: 'readiness',
      rate: 1,
      timeUnit: '1s',
      duration: DURATION,
      preAllocatedVUs: 2,
    },
  },
  thresholds: {
    'http_req_duration{kind:checkout}': ['p(95)<500'],
    'http_req_duration{kind:cart}': ['p(95)<200'],
    http_req_failed: ['rate==0'],
    'checks{check:readyz 200}': ['rate==1'],
    dropped_iterations: ['count==0'],
  },
  summaryTrendStats: ['avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

export function setup() {
  const ids = [];
  let cursor = null;
  for (let i = 0; i < 10; i++) {
    const res = http.get(`${BASE}/v1/products?limit=100` + (cursor ? `&cursor=${cursor}` : ''), { tags: { kind: 'setup' } });
    if (res.status !== 200) fail(`setup gagal: ${res.status}`);
    const page = res.json();
    page.items.filter((p) => p.available_stock >= 20).forEach((p) => ids.push(p.id));
    if (!page.next_cursor) break;
    cursor = page.next_cursor;
  }
  if (ids.length < 500) fail(`produk berstok cukup hanya ${ids.length}; jalankan loadtest/seed.sql`);
  return { ids };
}

export function checkout(data) {
  const cart = http.post(`${BASE}/v1/carts`, null, { tags: { kind: 'cart' } });
  if (!check(cart, { 'keranjang 201': (r) => r.status === 201 })) return;
  const { id, token } = cart.json();
  const auth = { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' };

  const picked = new Set();
  const n = 1 + Math.floor(Math.random() * 3);
  while (picked.size < n) picked.add(data.ids[Math.floor(Math.random() * data.ids.length)]);
  for (const pid of picked) {
    const put = http.put(`${BASE}/v1/carts/${id}/items/${pid}`, '{"quantity":1}', { headers: auth, tags: { kind: 'cart' } });
    check(put, { 'isi 200': (r) => r.status === 200 });
  }

  const key = `lt-${__VU}-${__ITER}-${Date.now()}`;
  const res = http.post(`${BASE}/v1/carts/${id}/checkout`, BODY, {
    headers: Object.assign({ 'Idempotency-Key': key }, auth),
    tags: { kind: 'checkout' },
  });
  check(res, { 'checkout 201': (r) => r.status === 201 });
}

export function readiness() {
  const res = http.get(`${BASE}/readyz`, { tags: { kind: 'readyz' } });
  check(res, { 'readyz 200': (r) => r.status === 200 });
}
