#!/usr/bin/env bash
# Ukuran DB untuk load test keluhan (TC-004-23, TC-004-31). Pemakaian: complaint-metrics.sh <dari> <sampai> <batas_detik>
# Menunggu semua keluhan order nomor <dari>..<sampai> keluar dari RECEIVED (maks <batas_detik>), lalu mencetak:
# jumlah, CLASSIFIED, PERLU_TRIASE, p95 latensi klasifikasi (detik, sejak kirim), throughput (keluhan/detik).
set -euo pipefail
from=$1 to=$2 limit=$3
q() { psql -h localhost -U pilot -d pilot_load -tAc "$1"; }
scope="FROM complaints c WHERE c.order_id::text LIKE '00000000-0000-4000-8000-%'
  AND right(c.order_id::text, 12)::int BETWEEN $from AND $to"
for _ in $(seq "$limit"); do
  [ "$(q "SELECT count(*) $scope AND c.status = 'RECEIVED'")" = "0" ] && break
  sleep 1
done
q "SELECT count(*),
          count(*) FILTER (WHERE c.status = 'CLASSIFIED'),
          count(*) FILTER (WHERE c.status = 'PERLU_TRIASE'),
          count(*) FILTER (WHERE c.status = 'RECEIVED'),
          round(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM h.created_at - c.created_at))::numeric, 2),
          round((count(*) / greatest(extract(epoch FROM max(h.created_at) - min(c.created_at)), 0.001))::numeric, 2)
   FROM complaints c LEFT JOIN complaint_status_history h ON h.complaint_id = c.id AND h.to_status <> 'RECEIVED'
   WHERE c.order_id::text LIKE '00000000-0000-4000-8000-%' AND right(c.order_id::text, 12)::int BETWEEN $from AND $to" \
  | tr '|' ' '
