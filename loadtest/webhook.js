// TC-003-21 (AC-003-14): 50 webhook PAID valid/detik selama 60 detik untuk 3.000 pembayaran PENDING
// (loadtest/seed-payments.sql). Tanda tangan HMAC-SHA256 dihitung di k6 dengan rahasia dari env (dibuat per run oleh
// workflow load; tidak pernah di repo). /readyz dipantau tiap detik.
// Jalankan: BASE_URL=http://127.0.0.1:8080 FAKEPAY_WEBHOOK_SECRET=... k6 run loadtest/webhook.js
import http from 'k6/http';
import { check } from 'k6';
import crypto from 'k6/crypto';
import exec from 'k6/execution';

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:8080';
const DURATION = __ENV.DURATION || '60s';
const PAYMENTS = Number(__ENV.PAYMENTS || 3000);
const SECRET = __ENV.FAKEPAY_WEBHOOK_SECRET;
if (!SECRET) throw new Error('FAKEPAY_WEBHOOK_SECRET wajib (sama dengan layanan)');

export const options = {
  scenarios: {
    webhook: {
      executor: 'constant-arrival-rate',
      exec: 'webhook',
      rate: Number(__ENV.RATE || 50),
      timeUnit: '1s',
      duration: DURATION,
      preAllocatedVUs: 20,
      maxVUs: 100,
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
    'http_req_duration{kind:webhook}': ['p(95)<200'],
    http_req_failed: ['rate==0'],
    'checks{check:webhook 200}': ['rate==1'],
    'checks{check:readyz 200}': ['rate==1'],
    dropped_iterations: ['count==0'],
  },
  summaryTrendStats: ['avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

export function webhook() {
  const i = exec.scenario.iterationInTest % PAYMENTS;
  const body = JSON.stringify({
    event_id: `lt-evt-${i}`,
    provider_ref: 'fp_lt' + String(i).padStart(19, '0'),
    status: 'PAID',
    amount: 1000,
    currency: 'IDR',
  });
  const ts = String(Math.floor(Date.now() / 1000));
  const res = http.post(`${BASE}/v1/webhooks/fakepay`, body, {
    headers: {
      'Content-Type': 'application/json',
      'X-Fakepay-Timestamp': ts,
      'X-Fakepay-Signature': crypto.hmac('sha256', SECRET, `${ts}.${body}`, 'hex'),
    },
    tags: { kind: 'webhook' },
  });
  check(res, { 'webhook 200': (r) => r.status === 200 });
}

export function readiness() {
  const res = http.get(`${BASE}/readyz`, { tags: { kind: 'readyz' } });
  check(res, { 'readyz 200': (r) => r.status === 200 });
}
