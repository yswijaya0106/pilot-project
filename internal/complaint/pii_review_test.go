package complaint

import (
	"errors"
	"strings"
	"testing"
)

// Review security T1 (004): reproduksi temuan B1, P1, P2, P3, S2, S4 dan keputusan PO 2026-12-06.

var home = Customer{Name: "Budi Uji", Email: "budi.uji@example.test", Phone: "0215550001", Address: "Jl. Contoh No. 1, Jakarta"}

// B1: telepon pelanggan order (termasuk telepon rumah yang tidak cocok pola seluler) disamarkan secara eksak.
func TestReviewB1_CustomerPhoneExact(t *testing.T) {
	got := MaskForModel("telp 0215550001 / (021) 555-0001 / +62215550001 / 62 21 555 0001", home)
	if strings.Contains(got, "5550001") || strings.Contains(got, "555-0001") || strings.Contains(got, "555 0001") {
		t.Fatalf("telepon pelanggan lolos: %s", got)
	}
	if !ContainsPII("hubungi 0215550001", home) || !ContainsPII("hubungi (021) 555-0001", home) {
		t.Fatal("telepon pelanggan tidak terdeteksi di ringkasan")
	}
}

// P1: pemisah selain satu spasi/strip, digit fullwidth, dan zero-width tidak meloloskan nomor.
func TestReviewP1_Separators(t *testing.T) {
	for _, v := range []string{
		"4111.1111.1111.1111", "4111  1111  1111  1111", "4111 – 1111 – 1111 – 1111", "4111_1111_1111_1111",
		"3174.0123.4567.8901", "3174/0123/4567/8901", "0812.3456.7890", "(0812) 3456 7890",
		"+62 (812) 3456-7890", "0812 - 3456 - 7890", "０８１２３４５６７８９０", "0812\u200b3456\u200b7890",
	} {
		if got := MaskForModel("x "+v+" y", cust); strings.ContainsAny(stripMarks(got), "0123456789") {
			t.Errorf("model: %q lolos: %q", v, got)
		}
		if !ContainsPII("x "+v+" y", cust) {
			t.Errorf("deteksi: %q tidak terdeteksi", v)
		}
	}
}

// Keputusan PO: saat SIMPAN hanya nomor kartu (Luhn 13–19 digit) dan NIK (16 digit) yang disamarkan; resi yang
// menempel huruf dan bagian UUID tetap utuh. Saat KIRIM semua deret ≥ 12 digit disamarkan.
func TestReviewS1_StoredOnlyCardsAndNIK(t *testing.T) {
	for _, v := range []string{"4111.1111.1111.1111", "4111  1111  1111  1111", "3174/0145/0590/0001", "5500 0000 0000 0004"} {
		if got := MaskStored("kartu " + v + " ya"); strings.ContainsAny(stripMarks(got), "0123456789") {
			t.Errorf("simpan: %q lolos: %q", v, got)
		}
	}
	for _, v := range []string{"JNE1234567890123", "resi JP12345678901234", "resi JNE4111111111111111", "kode AB3174012345678901X", "order 123e4567-e89b-12d3-a456-426614174000", "telp 0812 3456 7890", "rek 1234567890123"} {
		if got := MaskStored(v); got != v {
			t.Errorf("simpan: %q ikut berubah: %q", v, got)
		}
		if got := MaskForModel(v, cust); strings.Contains(v, "1234567890") && strings.Contains(got, "1234567890") {
			t.Errorf("model: deret panjang %q tidak disamarkan: %q", v, got)
		}
	}
}

// P2 + keputusan PO: setiap token nama ≥ 3 huruf disamarkan sebagai kata utuh; whitespace/tanda baca fleksibel.
func TestReviewP2_NameTokensAndAddress(t *testing.T) {
	for _, v := range []string{"Saya Budi kecewa", "Budi  Uji", "Budi\nUji", "Bu\u200bdi Uji", "pak budi, tolong", "Uji di sini"} {
		got := MaskForModel(v, cust)
		if strings.Contains(strings.ToLower(got), "budi") || strings.Contains(got, "Uji ") || strings.HasPrefix(got, "Uji") {
			t.Errorf("nama lolos dari %q: %q", v, got)
		}
		if !ContainsPII(v, cust) {
			t.Errorf("nama tidak terdeteksi di %q", v)
		}
	}
	for _, v := range []string{"Jl Contoh No 1 Jakarta", "jl. contoh no. 1 jakarta", "Jalan Contoh No. 1, Jakarta"} {
		if got := MaskForModel("kirim ke "+v, cust); strings.Contains(strings.ToLower(got), "contoh") {
			t.Errorf("alamat lolos dari %q: %q", v, got)
		}
	}
	if got := MaskForModel("Budiman dan Ujian", cust); !strings.Contains(got, "Budiman") || !strings.Contains(got, "Ujian") {
		t.Errorf("kata yang hanya diawali token nama ikut disamarkan: %q", got)
	}
}

// S2: email dengan apostrof, domain punycode, dan @ fullwidth.
func TestReviewS2_EmailVariants(t *testing.T) {
	for _, v := range []string{"budi'uji@example.test", "a@xn--80ak6aa92e.xn--p1ai", "siti.lain＠example.test"} {
		if got := MaskForModel("x "+v+" y", cust); strings.Contains(got, "@") || strings.Contains(got, "＠") || strings.Contains(got, "xn--") {
			t.Errorf("email %q lolos: %q", v, got)
		}
	}
}

// P3: ringkasan berisi NUL/kontrol/zero-width/bidi/U+FFFD ditolak sebagai keluaran tidak valid.
func TestReviewP3_ControlCharsInSummary(t *testing.T) {
	for _, sum := range []string{`x\u0000y`, `\u200b`, `\u202eabc`, `ok\u0007`, `�`} {
		if _, err := ParseOutput(out("LAINNYA", "NORMAL", "0.9", sum)); !errors.Is(err, ErrInvalidOutput) {
			t.Errorf("ringkasan %q: err = %v", sum, err)
		}
	}
}

// S4: keyakinan dibulatkan ke 2 desimal (sama dengan numeric(3,2)) sebelum ambang, agar audit konsisten.
func TestReviewS4_ConfidenceRounding(t *testing.T) {
	r, err := ParseOutput(out("LAINNYA", "NORMAL", "0.599", "ringkas"))
	if err != nil || r.Confidence != 0.60 {
		t.Fatalf("0.599 → %v, %v; ingin 0.60", r.Confidence, err)
	}
	if st, _ := Decide(r, cust); st != StatusClassified {
		t.Fatalf("0.60 setelah pembulatan: %s", st)
	}
}

// stripMarks membuang penanda [..] agar sisa digit asli terlihat.
func stripMarks(s string) string {
	for _, m := range []string{"[ANGKA]", "[TELEPON]", "[EMAIL]", "[NAMA]", "[ALAMAT]"} {
		s = strings.ReplaceAll(s, m, "")
	}
	return s
}

// Review agen CI PR #31: rentang keyakinan dicek sebelum dibulatkan; NIK harus berstruktur NIK (rekening 16 digit
// tetap); huruf/strip menempel simetris; telepon rumah orang lain disamarkan.
func TestReviewCI_ConfidenceRangeBeforeRounding(t *testing.T) {
	for _, c := range []string{"1.004", "-0.004"} {
		if _, err := ParseOutput(out("LAINNYA", "NORMAL", c, "ringkas")); !errors.Is(err, ErrInvalidOutput) {
			t.Errorf("keyakinan %s diterima", c)
		}
	}
}

func TestReviewCI_NIKStructure(t *testing.T) {
	if got := MaskStored("NIK 3174015505900001 ya"); strings.Contains(got, "3174") { // DKI, tgl 15 (+40 perempuan), Mei
		t.Errorf("NIK berstruktur tidak disamarkan: %s", got)
	}
	if got := MaskStored("rek 9988776655443322 ya"); !strings.Contains(got, "9988776655443322") { // provinsi 99 tidak ada
		t.Errorf("rekening 16 digit ikut disamarkan: %s", got)
	}
	if got := MaskStored("4111111111111111-ABC"); !strings.Contains(got, "4111111111111111") {
		t.Errorf("deret yang menempel strip+huruf di kanan ikut disamarkan: %s", got)
	}
}

func TestReviewCI_LandlineOthers(t *testing.T) {
	for _, v := range []string{"021 5550 0099", "(022) 7654321", "+62 21 5550099"} {
		if got := MaskForModel("telp "+v, cust); strings.ContainsAny(stripMarks(got), "0123456789") {
			t.Errorf("telepon rumah %q lolos: %s", v, got)
		}
	}
}
