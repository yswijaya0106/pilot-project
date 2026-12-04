package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"testing"
)

func decode(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &m); err != nil {
		t.Fatalf("log bukan satu baris JSON: %v (%q)", err, buf.String())
	}
	return m
}

func TestNew_WritesMandatoryFields(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(&buf, "info", "pilot-order", "1.2.3", "test")
	if err != nil {
		t.Fatal(err)
	}
	l.Info("service started")

	m := decode(t, &buf)
	for k, want := range map[string]string{
		"level": "INFO", "msg": "service started",
		"service.name": "pilot-order", "service.version": "1.2.3", "deployment.environment": "test",
	} {
		if m[k] != want {
			t.Errorf("field %q = %v, want %q", k, m[k], want)
		}
	}
	ts, _ := m["timestamp"].(string)
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`).MatchString(ts) {
		t.Errorf("timestamp = %q, want UTC RFC 3339 dengan milidetik", ts)
	}
}

func TestNew_RespectsLevel(t *testing.T) {
	var buf bytes.Buffer
	l, _ := New(&buf, "warn", "s", "v", "e")
	l.Info("hidden")
	if buf.Len() != 0 {
		t.Fatalf("INFO tertulis pada level warn: %q", buf.String())
	}
}

func TestNew_RejectsUnknownLevel(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, "verbose", "s", "v", "e"); err == nil {
		t.Fatal("error = nil, want error untuk level tidak dikenal")
	}
}

func TestNew_RedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	l, _ := New(&buf, "info", "s", "v", "e")
	l.Info("login", "password", "rahasia123", "authorization", "Bearer abc", "api_token", "tok-xyz", "order_id", "o-1")

	out := buf.String()
	for _, secret := range []string{"rahasia123", "Bearer abc", "tok-xyz"} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q bocor ke log: %s", secret, out)
		}
	}
	if m := decode(t, &buf); m["order_id"] != "o-1" {
		t.Errorf("field aman ikut tersensor: %v", m["order_id"])
	}
}

func TestFrom_ReturnsContextLoggerOrDefault(t *testing.T) {
	if From(context.Background()) != slog.Default() {
		t.Fatal("From(ctx kosong) bukan slog.Default()")
	}
	l := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	if From(WithLogger(context.Background(), l)) != l {
		t.Fatal("From tidak mengembalikan logger yang disimpan di context")
	}
}

func TestNew_DoesNotRedactSafeFieldsContainingSensitiveSubstrings(t *testing.T) {
	var buf bytes.Buffer
	l, _ := New(&buf, "info", "s", "v", "e")
	l.Info("order", "shipping_method", "reguler", "opinion_score", 4, "x_api_key", "k-123")

	m := decode(t, &buf)
	if m["shipping_method"] != "reguler" || m["opinion_score"] != float64(4) {
		t.Errorf("field aman tersensor: %v", m)
	}
	if m["x_api_key"] != "[REDACTED]" {
		t.Errorf("x_api_key = %v, want [REDACTED]", m["x_api_key"])
	}
}
