// TC-001-13 (AC-001-9): 200 request/detik selama 60 detik, campuran daftar (70%) dan detail (30%).
// Jalankan: BASE_URL=http://127.0.0.1:8080 k6 run loadtest/catalog.js
import http from 'k6/http';
import { check, fail } from 'k6';

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:8080';

export const options = {
  scenarios: {
    catalog: {
      executor: 'constant-arrival-rate',
      rate: Number(__ENV.RATE || 200),
      timeUnit: '1s',
      duration: __ENV.DURATION || '60s',
      preAllocatedVUs: 50,
      maxVUs: 200,
    },
  },
  thresholds: {
    'http_req_duration{kind:list}': ['p(95)<200'],
    'http_req_duration{kind:detail}': ['p(95)<200'],
    http_req_failed: ['rate==0'],
    dropped_iterations: ['count==0'], // generator beban harus mampu mencapai 200 rps (standar 7.2: bedakan batas target vs batas generator)
  },
  summaryTrendStats: ['avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

export function setup() {
  const ids = [];
  const cursors = [null];
  let cursor = null;
  for (let i = 0; i < 5; i++) {
    const url = `${BASE}/v1/products?limit=100` + (cursor ? `&cursor=${cursor}` : '');
    const res = http.get(url, { tags: { kind: 'setup' } });
    if (res.status !== 200) fail(`setup gagal: ${res.status} ${res.body}`);
    const page = res.json();
    page.items.forEach((p) => ids.push(p.id));
    if (!page.next_cursor) break;
    cursor = page.next_cursor;
    cursors.push(cursor);
  }
  if (ids.length < 100) fail(`data seed kurang: ${ids.length} produk; jalankan loadtest/seed.sql`);
  return { ids, cursors };
}

export default function (data) {
  if (Math.random() < 0.7) {
    const c = data.cursors[Math.floor(Math.random() * data.cursors.length)];
    const res = http.get(`${BASE}/v1/products?limit=20` + (c ? `&cursor=${c}` : ''), { tags: { kind: 'list' } });
    check(res, { 'daftar 200': (r) => r.status === 200 });
  } else {
    const id = data.ids[Math.floor(Math.random() * data.ids.length)];
    const res = http.get(`${BASE}/v1/products/${id}`, { tags: { kind: 'detail' } });
    check(res, { 'detail 200': (r) => r.status === 200 });
  }
}
