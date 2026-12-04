# Diskusi PR untuk model: komentar bot (akun berakhiran [bot] / github-actions, termasuk review AI sebelumnya) dibuang,
# sesuai standar 4.1 "abaikan komentar bot sendiri". Komentar manusia tetap dikirim walau mengutip review AI.
.comments[]
| select((.author.login | test("\\[bot\\]$|^github-actions$")) | not)
| "## \(.author.login)\n\(.body)\n"
