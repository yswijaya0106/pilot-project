# Diskusi PR untuk model: komentar bot (akun berakhiran [bot] / github-actions) dan review AI sebelumnya (penanda
# ai-review) dibuang, sesuai standar 4.1 "abaikan komentar bot sendiri".
.comments[]
| select((.author.login | test("\\[bot\\]$|^github-actions$")) | not)
| select(.body | contains("<!-- ai-review:") | not)
| "## \(.author.login)\n\(.body)\n"
