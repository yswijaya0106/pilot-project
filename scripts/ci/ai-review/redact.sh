#!/usr/bin/env bash
# Sensor pola secret umum di stdin sebelum diposting (standar 8, agen di CI butir 3): Anthropic (sk-ant-…),
# DeepSeek/OpenAI-style (sk- diikuti ≥ 20 karakter alfanumerik, '-' atau '_'), dan token GitHub (gh[pousr]_…).
sed -E 's/(sk-ant-[A-Za-z0-9_-]{4})[A-Za-z0-9_-]+/\1[DISENSOR]/g; s/(sk-[A-Za-z0-9_-]{4})[A-Za-z0-9_-]{16,}/\1[DISENSOR]/g; s/(gh[pousr]_[A-Za-z0-9]{4})[A-Za-z0-9]+/\1[DISENSOR]/g'
