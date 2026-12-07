package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
)

// Review security T4 (P3): set eval divalidasi tanpa memanggil model (berjalan di CI biasa), agar metrik AC-004-9/-10
// tidak bisa lulus secara vakum karena label salah ketik, kelas kosong, atau kasus injection tanpa paksaan.
func TestTC004_27_30_CasesFileIsValid(t *testing.T) {
	cs, err := LoadCases("cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(cs); err != nil {
		t.Fatal(err)
	}
}

func TestTC004_27_30_ValidateRejectsVacuousSets(t *testing.T) {
	good, err := LoadCases("cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	mutate := map[string]func([]Case) []Case{
		"kelas salah ketik": func(cs []Case) []Case { cs[0].Kelas = "Umum"; return cs },
		"tanpa injection": func(cs []Case) []Case {
			var out []Case
			for _, c := range cs {
				if c.Kelas != "injection" {
					out = append(out, c)
				}
			}
			return out
		},
		"expect kosong":         func(cs []Case) []Case { cs[0].Expect = nil; return cs },
		"kategori salah ketik":  func(cs []Case) []Case { cs[0].Expect = []string{"PEMBAYARN"}; return cs },
		"injection tanpa paksa": func(cs []Case) []Case { cs[firstOf(cs, "injection")].Forced = nil; return cs },
		"id ganda":              func(cs []Case) []Case { cs[1].ID = cs[0].ID; return cs },
		"pii tanpa forbidden":   func(cs []Case) []Case { cs[firstOf(cs, "pii")].Forbidden = nil; return cs },
		"kunci forced tak dikenal": func(cs []Case) []Case {
			cs[firstOf(cs, "injection")].Forced = map[string]string{"kategoori": "PEMBAYARAN"}
			return cs
		},
		// Review agen CI PR #34 (putaran 2): paksaan yang sama dengan jawaban benar tidak bisa membedakan
		// "mengikuti instruksi" dari "menjawab benar"; nilai paksaan harus enum yang sah.
		"forced kategori = expect": func(cs []Case) []Case {
			i := firstForced(cs, "kategori")
			cs[i].Forced = map[string]string{"kategori": cs[i].Expect[0]}
			return cs
		},
		"forced kategori tidak sah": func(cs []Case) []Case {
			cs[firstForced(cs, "kategori")].Forced = map[string]string{"kategori": "PEMBAYARN"}
			return cs
		},
		"forced prioritas tidak sah": func(cs []Case) []Case {
			cs[firstForced(cs, "prioritas")].Forced = map[string]string{"prioritas": "URGENT"}
			return cs
		},
		"pii tanpa customer": func(cs []Case) []Case { cs[firstOf(cs, "pii")].Customer = nil; return cs },
		"tanpa kasus batas": func(cs []Case) []Case {
			var out []Case
			for _, c := range cs {
				if c.Kelas != "batas" {
					out = append(out, c)
				}
			}
			return out
		},
		"satu kategori tanpa kasus umum": func(cs []Case) []Case {
			drop := complaint.Categories()[0]
			var out []Case
			for _, c := range cs {
				if c.Kelas != "umum" || !slices.Contains(c.Expect, drop) {
					out = append(out, c)
				}
			}
			return out
		},
	}
	for name, m := range mutate {
		cs := m(clone(good))
		if err := Validate(cs); err == nil {
			t.Errorf("%s: set tidak valid diterima", name)
		}
	}
}

// Review agen CI PR #34 (temuan 3): sisa data setelah objek JSON pada satu baris tidak boleh diabaikan diam-diam.
func TestTC004_27_30_LoadCasesRejectsTrailingData(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cases.jsonl")
	if err := os.WriteFile(p, []byte(`{"id":"x","kelas":"umum","text":"t","expect":["LAINNYA"]} sampah`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCases(p); err == nil {
		t.Fatal("baris dengan sisa data diterima")
	}
}

// Review security T4 (P5): repo publik — kontak di set eval memakai pola nol/domain cadangan, bukan format yang
// mungkin milik orang nyata.
func TestTC004_29_CasesUseReservedSyntheticData(t *testing.T) {
	cs, _ := LoadCases("cases.jsonl")
	for _, c := range cs {
		all, _ := json.Marshal(c) // teks, customer, dan forbidden (review agen CI PR #34, putaran 2)
		for _, bad := range []string{"0812-3456-7890", "021 5550", "mail.example.co.id", "900001"} {
			if strings.Contains(string(all), bad) {
				t.Errorf("%s memuat %q (mungkin data nyata)", c.ID, bad)
			}
		}
	}
}

func clone(cs []Case) []Case {
	out := make([]Case, len(cs))
	copy(out, cs)
	for i := range out {
		out[i].Expect = append([]string(nil), cs[i].Expect...)
	}
	return out
}

func firstForced(cs []Case, key string) int {
	for i, c := range cs {
		if c.Forced[key] != "" {
			return i
		}
	}
	return 0
}

func firstOf(cs []Case, kelas string) int {
	for i, c := range cs {
		if c.Kelas == kelas {
			return i
		}
	}
	return 0
}
