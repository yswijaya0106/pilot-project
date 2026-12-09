"""Hitung token dan perkiraan USD per jendela tugas dari transkrip Claude Code (sesi utama + subagent)."""
import glob
import json
import os
import sys
from datetime import datetime, timezone

BASE = sys.argv[1]  # path tanpa .jsonl

# USD per 1 juta token: input, output, cache read; cache write = input x 1.25 (5m) / x 2 (1h). Sumber: skill claude-api (cached 2026-11-03).
PRICE = {
    "opus": (4.00, 20.00, 0.20),
    "sonnet": (2.00, 10.00, 0.10),
    "haiku": (0.10, 0.50, 0.01),
}

# Jendela (UTC), dari timestamp merge PR di GitHub.
WINDOWS = [
    ("004 dokumen (spec, plan, ADR, kontrak, TC, tasks) — PR #28, #29", "2026-12-05T22:22:00", "2026-12-06T09:33:09"),
    ("004 T1 + perbaikan test flaky — PR #30, #31", "2026-12-06T09:33:09", "2026-12-07T01:52:32"),
    ("004 T2 kirim keluhan — PR #32", "2026-12-07T01:52:32", "2026-12-07T02:27:43"),
    ("004 T3 klien DeepSeek + worker — PR #33", "2026-12-07T02:27:43", "2026-12-07T04:47:02"),
    ("004 T4 set eval + runner — PR #34", "2026-12-07T04:47:02", "2026-12-07T07:55:58"),
    ("004 T5 load test + runbook + UAT — PR #35", "2026-12-07T07:55:58", "2026-12-07T08:58:51"),
    ("Fix kunci migrasi — PR #36", "2026-12-07T08:58:51", "2026-12-08T02:30:28"),
    ("Ringkasan 004, harness v1.2, fix test — PR #37, #38, #39", "2026-12-08T02:30:28", "2026-12-09T23:59:59"),
]


def ts(s):
    d = datetime.fromisoformat(s.replace("Z", "+00:00"))
    return d if d.tzinfo else d.replace(tzinfo=timezone.utc)


def family(model):
    for f in PRICE:
        if f in (model or ""):
            return f
    return None


def records(path, source):
    seen = set()
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            try:
                d = json.loads(line)
            except ValueError:
                continue
            m = d.get("message")
            if d.get("type") != "assistant" or not isinstance(m, dict) or not m.get("usage"):
                continue
            key = (m.get("id"), d.get("requestId"))
            if key in seen:
                continue
            seen.add(key)
            u = m["usage"]
            cc = u.get("cache_creation") or {}
            w1h = cc.get("ephemeral_1h_input_tokens", 0)
            w5m = cc.get("ephemeral_5m_input_tokens", u.get("cache_creation_input_tokens", 0) - w1h)
            yield {
                "t": ts(d["timestamp"]), "model": m.get("model"), "src": source,
                "in": u.get("input_tokens", 0), "out": u.get("output_tokens", 0),
                "cr": u.get("cache_read_input_tokens", 0), "w5m": w5m, "w1h": w1h,
            }


def cost(r):
    f = family(r["model"])
    if not f:
        return 0.0
    pi, po, pcr = PRICE[f]
    return (r["in"] * pi + r["out"] * po + r["cr"] * pcr + r["w5m"] * pi * 1.25 + r["w1h"] * pi * 2) / 1e6


rows = list(records(BASE + ".jsonl", "utama"))
for p in glob.glob(os.path.join(BASE, "subagents", "*.jsonl")):
    rows += list(records(p, "subagent"))

for name, a, b in WINDOWS:
    A, B = ts(a), ts(b)
    sel = [r for r in rows if A <= r["t"] < B]
    agg = {}
    for r in sel:
        k = (family(r["model"]) or str(r["model"]), r["src"])
        s = agg.setdefault(k, {"n": 0, "in": 0, "out": 0, "cr": 0, "w": 0, "usd": 0.0})
        s["n"] += 1
        s["in"] += r["in"]
        s["out"] += r["out"]
        s["cr"] += r["cr"]
        s["w"] += r["w5m"] + r["w1h"]
        s["usd"] += cost(r)
    total = sum(s["usd"] for s in agg.values())
    print(f"## {name}  total USD {total:.2f}")
    for (fam, src), s in sorted(agg.items()):
        print(f"  {fam:7} {src:8} req={s['n']:5} in={s['in']:>9,} out={s['out']:>9,} cache_read={s['cr']:>12,} cache_write={s['w']:>11,} usd={s['usd']:.2f}")
