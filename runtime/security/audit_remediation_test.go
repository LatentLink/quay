package security_test

import (
	"testing"

	"github.com/LatentLink/quay/runtime/security"
)

func BenchmarkRedactorStringAndMap(b *testing.B) {
	redactor := security.NewRedactor("alpha-secret", "beta-secret", "gamma-secret")
	payload := map[string]any{
		"note": "value alpha-secret and beta-secret", "api_key": "raw",
		"nested": map[string]any{"token": "gamma-secret", "ok": "plain"},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if got := redactor.RedactString("value alpha-secret tail"); got != "value [REDACTED] tail" {
			b.Fatalf("RedactString() = %q", got)
		}
		if got := redactor.RedactMap(payload); got["api_key"] != "[REDACTED]" {
			b.Fatalf("RedactMap() = %+v", got)
		}
	}
}
