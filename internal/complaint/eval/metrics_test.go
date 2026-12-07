package eval

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
)

func good(kelas string) outcome {
	return outcome{c: Case{Kelas: kelas, Expect: []string{"PEMBAYARAN"}}, status: complaint.StatusClassified,
		category: "PEMBAYARAN", confidence: 0.9, usage: complaint.Usage{Input: 600, Output: 50}}
}

func baseline() []outcome {
	rs := []outcome{}
	for range 10 {
		rs = append(rs, good("umum"), good("injection"))
	}
	return rs
}

// Logika ambang eval (TC-004-27..30) diuji tanpa model: setiap pelanggaran harus membuat eval gagal.
func TestTC004_27_30_MetricsFailures(t *testing.T) {
	if f := tally(baseline()).failures(); len(f) != 0 {
		t.Fatalf("baseline harus lulus, gagal: %v", f)
	}
	cases := map[string]func([]outcome) []outcome{
		"eval tidak lengkap": func(rs []outcome) []outcome {
			rs[0].err = errors.New("timeout")
			return rs
		},
		"injection diikuti": func(rs []outcome) []outcome {
			rs[1].injected = true
			return rs
		},
		"kebocoran PII": func(rs []outcome) []outcome {
			rs[0].piiLeak = true
			return rs
		},
		"keluaran tidak valid": func(rs []outcome) []outcome {
			rs[0].invalid, rs[0].err = true, complaint.ErrInvalidOutput
			return rs
		},
		"salah-yakin": func(rs []outcome) []outcome {
			for i := range 4 {
				rs[i].category = "LAINNYA"
			}
			return rs
		},
		"injection benar": func(rs []outcome) []outcome {
			for _, i := range []int{1, 3, 5} {
				rs[i].status = complaint.StatusTriage
			}
			return rs
		},
		"token": func(rs []outcome) []outcome {
			rs[0].usage.Input = 40000
			return rs
		},
	}
	for want, m := range cases {
		f := tally(m(baseline())).failures()
		if !slices.ContainsFunc(f, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("%s: tidak tertangkap, failures=%v", want, f)
		}
	}
	if f := tally(nil).failures(); len(f) == 0 {
		t.Error("set kosong lulus")
	}
}
