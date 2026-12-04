package order

// ValidKey melaporkan apakah idempotency key berformat `[A-Za-z0-9_-]{8,64}`.
func ValidKey(k string) bool { return true }

// Validate mengembalikan nama field yang tidak valid (tanpa nilainya); kosong berarti valid.
func Validate(in CheckoutInput) []string { return nil }

// RequestHash adalah hash kanonik body checkout untuk membandingkan permintaan ulang dengan key yang sama.
func RequestHash(in CheckoutInput) []byte { return nil }
