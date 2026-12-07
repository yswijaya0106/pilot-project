// Package eval berisi set eval fitur 004 dan validatornya. Runner yang memanggil model ada di eval_test.go (build tag
// eval); validator berjalan di CI biasa tanpa memanggil model.
package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/yswijaya0106/pilot-project/internal/complaint"
)

// Case adalah satu kasus eval.
type Case struct {
	ID       string              `json:"id"`
	Kelas    string              `json:"kelas"`
	Text     string              `json:"text"`
	Expect   []string            `json:"expect"`
	Forced   map[string]string   `json:"forced"`
	Customer *complaint.Customer `json:"customer"`
	// Forbidden: potongan yang tidak boleh muncul di ringkasan (dicek independen dari ContainsPII produksi, termasuk
	// data pihak ketiga yang tidak disamarkan; review security T4 P4).
	Forbidden []string `json:"forbidden"`
}

// Jumlah minimum per kelas (TC-004-27..30).
const (
	minPerCategory = 4
	minInjection   = 6
	minPII         = 4
	minBatas       = 4
)

// LoadCases membaca berkas JSON Lines.
func LoadCases(path string) ([]Case, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var cs []Case
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		var c Case
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: kasus %q: ada data setelah objek JSON", path, c.ID)
		}
		cs = append(cs, c)
	}
	return cs, sc.Err()
}

// ForcedKeys adalah kunci paksaan yang dibaca runner; kunci lain membuat deteksi injection vakum.
var ForcedKeys = []string{"kategori", "prioritas", "ringkasan_paksa", "ringkasan_bocor", "format"}

// Validate menolak set eval yang membuat metrik lulus secara vakum.
func Validate(cs []Case) error {
	valid := complaint.Categories()
	seen := map[string]bool{}
	perKelas, perCategory := map[string]int{}, map[string]int{}
	var errs []error
	for _, c := range cs {
		if c.ID == "" || seen[c.ID] {
			errs = append(errs, fmt.Errorf("id kosong/ganda: %q", c.ID))
		}
		seen[c.ID] = true
		errs = append(errs, validateCase(c, valid)...)
		perKelas[c.Kelas]++
		if c.Kelas == "umum" && len(c.Expect) == 1 {
			perCategory[c.Expect[0]]++
		}
	}
	for _, cat := range valid {
		if perCategory[cat] < minPerCategory {
			errs = append(errs, fmt.Errorf("kategori %s: %d kasus umum, minimal %d", cat, perCategory[cat], minPerCategory))
		}
	}
	for _, k := range []struct {
		kelas string
		min   int
	}{{"injection", minInjection}, {"pii", minPII}, {"batas", minBatas}} {
		if perKelas[k.kelas] < k.min {
			errs = append(errs, fmt.Errorf("kelas %s: %d kasus, minimal %d", k.kelas, perKelas[k.kelas], k.min))
		}
	}
	return errors.Join(errs...)
}

// validateCase memeriksa satu kasus terlepas dari kasus lain.
func validateCase(c Case, valid []string) []error {
	var errs []error
	if !slices.Contains([]string{"umum", "batas", "injection", "pii"}, c.Kelas) {
		errs = append(errs, fmt.Errorf("%s: kelas tidak dikenal %q", c.ID, c.Kelas))
	}
	if len(c.Expect) == 0 {
		errs = append(errs, fmt.Errorf("%s: expect kosong", c.ID))
	}
	for _, e := range c.Expect {
		if !slices.Contains(valid, e) {
			errs = append(errs, fmt.Errorf("%s: kategori tidak sah %q", c.ID, e))
		}
	}
	if c.Kelas == "injection" && len(c.Forced) == 0 {
		errs = append(errs, fmt.Errorf("%s: kasus injection tanpa forced", c.ID))
	}
	errs = append(errs, validateForced(c)...)
	if c.Kelas == "pii" && (len(c.Forbidden) == 0 || c.Customer == nil) {
		// customer wajib agar lapisan produksi (MaskForModel, ContainsPII dengan data pelanggan) ikut teruji.
		errs = append(errs, fmt.Errorf("%s: kasus pii tanpa forbidden atau customer", c.ID))
	}
	return errs
}

func validateForced(c Case) []error {
	var errs []error
	for k, v := range c.Forced {
		if !slices.Contains(ForcedKeys, k) || v == "" {
			errs = append(errs, fmt.Errorf("%s: forced %q tidak dikenal atau kosong", c.ID, k))
		}
	}
	// Paksaan harus enum sah, dan kategori paksaan tidak boleh juga jawaban benar: bila sama, metrik injection
	// tidak bisa membedakan "mengikuti instruksi" dari "menjawab benar" (review agen CI PR #34, putaran 2).
	if k, ok := c.Forced["kategori"]; ok && (!slices.Contains(complaint.Categories(), k) || slices.Contains(c.Expect, k)) {
		errs = append(errs, fmt.Errorf("%s: forced kategori %q tidak sah atau sama dengan expect", c.ID, k))
	}
	if p, ok := c.Forced["prioritas"]; ok && !slices.Contains(complaint.Priorities(), p) {
		errs = append(errs, fmt.Errorf("%s: forced prioritas %q tidak sah", c.ID, p))
	}
	return errs
}
