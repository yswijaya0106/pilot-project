package httpx

import "testing"

// TC-001-15 (AC-001-10): parsing traceparent W3C.
func TestTC001_15_ParseTraceparent(t *testing.T) {
	const valid = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	tid, pid, ok := ParseTraceparent(valid)
	if !ok || tid != "4bf92f3577b34da6a3ce929d0e0e4736" || pid != "00f067aa0ba902b7" {
		t.Fatalf("ParseTraceparent(valid) = %q, %q, %v", tid, pid, ok)
	}

	invalid := map[string]string{
		"kosong":            "",
		"versi ff":          "ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"trace id nol":      "00-00000000000000000000000000000000-00f067aa0ba902b7-01",
		"parent id nol":     "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",
		"panjang salah":     "00-4bf92f3577b34da6a3ce929d0e0e47-00f067aa0ba902b7-01",
		"huruf besar":       "00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01",
		"bukan hex":         "00-4bf92f3577b34da6a3ce929d0e0zzzz-00f067aa0ba902b7-01",
		"bagian kurang":     "00-4bf92f3577b34da6a3ce929d0e0e4736-01",
		"injeksi baris log": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01\n{\"level\":\"ERROR\"}",
	}
	for name, h := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, _, ok := ParseTraceparent(h); ok {
				t.Fatalf("ParseTraceparent(%q) ok = true, want false", h)
			}
		})
	}
}
