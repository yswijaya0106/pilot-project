package ids

import "testing"

func TestValid(t *testing.T) {
	for _, ok := range []string{"0b9a4f3e-8a2c-4d1e-9f00-1234567890ab", "0B9A4F3E-8A2C-4D1E-9F00-1234567890AB"} {
		if !Valid(ok) {
			t.Errorf("Valid(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "abc", "123", "0b9a4f3e8a2c4d1e9f001234567890ab", "0b9a4f3e-8a2c-4d1e-9f00-1234567890ag", "' OR 1=1 --"} {
		if Valid(bad) {
			t.Errorf("Valid(%q) = true", bad)
		}
	}
}
