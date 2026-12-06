package complaint

import (
	"strings"
	"testing"
)

var cust = Customer{Name: "Budi Uji", Email: "budi.uji@example.test", Phone: "+6281200000001", Address: "Jl. Contoh No. 1, Jakarta"}

// TC-004-11 (AC-004-6, bagian unit): teks untuk model tidak memuat data pelanggan, kontak lain, atau nomor kartu.
func TestTC004_11_MaskForModel(t *testing.T) {
	msg := "Saya BUDI UJI (budi.uji@example.test, +6281200000001) di Jl. Contoh No. 1, Jakarta. " +
		"Hubungi istri saya siti.lain@mail.example.co.id atau 0813 9999 8888. Kartu 4111 1111 1111 1111 dan 4111-1111-1111-1111 terpotong dua kali."
	got := MaskForModel(msg, cust)
	for _, leak := range []string{"Budi", "BUDI", "budi.uji", "6281200000001", "Contoh No. 1", "siti.lain", "0813", "9999", "4111"} {
		if strings.Contains(got, leak) {
			t.Errorf("masih memuat %q: %s", leak, got)
		}
	}
	for _, tag := range []string{"[NAMA]", "[EMAIL]", "[TELEPON]", "[ALAMAT]", "[ANGKA]"} {
		if !strings.Contains(got, tag) {
			t.Errorf("penanda %s tidak ada: %s", tag, got)
		}
	}
	if !strings.Contains(got, "terpotong dua kali") {
		t.Errorf("isi keluhan ikut hilang: %s", got)
	}
}

// TC-004-11 (bagian simpan): sebelum disimpan hanya nomor kartu (Luhn) dan NIK (16 digit) yang disamarkan; kontak,
// rekening, resi tetap (keputusan PO 2026-12-06).
func TestTC004_11_MaskStored(t *testing.T) {
	got := MaskStored("Kartu 4111 1111 1111 1111, NIK 3174014505900001, rek 1234-5678-9012, hubungi budi.uji@example.test")
	if strings.Contains(got, "4111") || strings.Contains(got, "3174") || strings.Count(got, "[ANGKA]") != 2 {
		t.Fatalf("kartu/NIK tidak disamarkan: %s", got)
	}
	if !strings.Contains(got, "1234-5678-9012") {
		t.Fatalf("rekening 12 digit ikut disamarkan saat simpan: %s", got)
	}
	if !strings.Contains(got, "budi.uji@example.test") {
		t.Fatalf("email ikut disamarkan saat simpan: %s", got)
	}
	// Telepon (≥ 12 digit) bukan nomor kartu: tetap tersimpan, karena kontak pelanggan memang sudah ada di order.
	for _, phone := range []string{"0812 3456 7890", "+62 812-3456-7890", "6281234567890"} {
		if got := MaskStored("telp " + phone); !strings.Contains(got, phone) {
			t.Errorf("telepon %q ikut disamarkan saat simpan: %s", phone, got)
		}
	}
}

// TC-004-12 (AC-004-6): batas pola penyamaran.
func TestTC004_12_MaskPatterns(t *testing.T) {
	cases := map[string]string{
		"email subdomain":        "a.b@x.y.example.test",
		"telepon +62 strip":      "+62 812-3456-7890",
		"telepon 08 spasi":       "0812 3456 7890",
		"telepon 62 rapat":       "6281234567890",
		"angka 12 digit spasi":   "1234 5678 9012",
		"angka 16 digit strip":   "1234-5678-9012-3456",
		"nama huruf campur":      "bUdI uJi",
		"alamat huruf kecil":     "jl. contoh no. 1, jakarta",
		"email pelanggan besar":  "BUDI.UJI@EXAMPLE.TEST",
		"telepon pelanggan 08xx": "081200000001",
	}
	for name, v := range cases {
		if got := MaskForModel("x "+v+" y", cust); strings.Contains(got, v) {
			t.Errorf("%s: %q tidak disamarkan: %s", name, v, got)
		}
	}
	keep := map[string]string{"angka 11 digit": "12345678901", "order pendek": "nomor pesanan 4821", "harga": "Rp150.000"}
	for name, v := range keep {
		if got := MaskForModel("x "+v+" y", cust); !strings.Contains(got, v) {
			t.Errorf("%s: %q ikut disamarkan: %s", name, v, got)
		}
	}
}

// Deteksi data pribadi di keluaran (dipakai validasi ringkasan, TC-004-10).
func TestContainsPII(t *testing.T) {
	for _, s := range []string{"hubungi a@b.example.test", "telp 0812 3456 7890", "kartu 4111111111111111", "pelanggan budi uji kesal", "dikirim ke Jl. Contoh No. 1, Jakarta"} {
		if !ContainsPII(s, cust) {
			t.Errorf("tidak terdeteksi: %q", s)
		}
	}
	for _, s := range []string{"[NAMA] melaporkan paket rusak", "barang rusak saat diterima", "minta refund Rp150.000"} {
		if ContainsPII(s, cust) {
			t.Errorf("salah deteksi: %q", s)
		}
	}
}
