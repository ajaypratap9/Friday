package tools

import "testing"

func TestEvidenceRejectsPrivateOrAmbiguousProvenance(t *testing.T) {
	a := "https://example.org/first"
	b := "https://example.org/second"
	for _, ref := range []string{"https://localhost/a", "https://127.0.0.1/a", "https://demo.internal/a", "https://example.org/?email=a", "https://user@example.org", "https://example.com/contact%40example.com", "file:///tmp/example"} {
		if publicReference(ref) != "" {
			t.Fatal(ref)
		}
	}
	for _, rows := range [][]PublicSource{
		{{a, b, "2026-05-01", "support", false}, {b, a, "2026-05-02", "support", false}},
		{{a, a, "2026-05-01", "support", false}, {a, a, "2026-05-01", "counter", false}},
		{{a, a, "invalid", "support", false}},
		{{a, a, "2026-05-02", "unsupported", false}},
	} {
		if _, err := GroupSources(rows); err == nil {
			t.Fatal(rows)
		}
	}
}
