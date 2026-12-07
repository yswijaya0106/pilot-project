// TC-004-23 dan TC-004-31 (AC-004-13): kirim keluhan dengan penyedia tiruan (loadtest/fakeprovider), satu keluhan per
// order dari loadtest/seed-complaints.sql. Fase (env PHASE):
//   submit  — 20 keluhan/detik × 60 s (order 0–1.199): POST p95 ≤ 200 ms, 0 × 5xx, 0 iterasi terbuang.
//   steady  — 2 keluhan/detik × 60 s (order 1.200–1.319): latensi klasifikasi diukur di DB oleh workflow.
//   burst   — 300 keluhan sekaligus (order 1.320–1.619): throughput worker diukur di DB oleh workflow.
// Jalankan: BASE_URL=http://127.0.0.1:8080 PHASE=submit k6 run loadtest/complaint.js
import http from 'k6/http';
import { check } from 'k6';
import exec from 'k6/execution';

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:8080';
const PHASE = __ENV.PHASE || 'submit';
const phases = {
  submit: {
    offset: 0,
    count: 1200,
    scenario: { executor: 'constant-arrival-rate', rate: 20, timeUnit: '1s', duration: '60s', preAllocatedVUs: 20, maxVUs: 100 },
    thresholds: { 'http_req_duration{kind:complaint}': ['p(95)<200'], dropped_iterations: ['count==0'] },
  },
  steady: {
    offset: 1200,
    count: 120,
    scenario: { executor: 'constant-arrival-rate', rate: 2, timeUnit: '1s', duration: '60s', preAllocatedVUs: 5, maxVUs: 20 },
    thresholds: {},
  },
  burst: {
    offset: 1320,
    count: 300,
    scenario: { executor: 'shared-iterations', iterations: 300, vus: 50, maxDuration: '60s' },
    thresholds: {},
  },
};
const phase = phases[PHASE];
if (!phase) throw new Error(`PHASE tidak dikenal: ${PHASE}`);

export const options = {
  scenarios: { [PHASE]: { ...phase.scenario, exec: 'complaint' } },
  thresholds: {
    ...phase.thresholds,
    http_req_failed: ['rate==0'],
    'checks{check:complaint 202}': ['rate==1'],
  },
};

const MESSAGES = [
  'Paket pesanan belum sampai sejak tiga hari, mohon dibantu cek ke kurir.',
  'Barang yang diterima tidak sesuai dengan yang dipesan, warnanya berbeda.',
  'Pembayaran sudah terpotong tetapi status pesanan masih menunggu pembayaran.',
];

export function complaint() {
  // constant-arrival-rate kadang memulai satu iterasi lebih; jangan sampai menyentuh order fase berikutnya.
  if (exec.scenario.iterationInTest >= phase.count) return;
  const n = phase.offset + exec.scenario.iterationInTest;
  const id = `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
  const token = `ltc${String(n).padStart(8, '0')}`;
  const res = http.post(`${BASE}/v1/orders/${id}/complaints`, JSON.stringify({ message: MESSAGES[n % MESSAGES.length] }), {
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, 'Idempotency-Key': `ltc-${String(n).padStart(8, '0')}` },
    tags: { kind: 'complaint', name: 'POST /v1/orders/{id}/complaints' },
  });
  check(res, { 'complaint 202': (r) => r.status === 202 });
}
