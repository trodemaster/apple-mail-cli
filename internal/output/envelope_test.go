package output

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEnvelopeShape(t *testing.T) {
	m := newMeta("x")
	m.CachedAt = time.Unix(0, 0).UTC().Format(time.RFC3339)
	b, err := json.Marshal(Envelope{OK: true, Data: []int{1}, Meta: m})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(b, &got)
	for _, k := range []string{"ok", "data", "error", "meta"} {
		if _, ok := got[k]; !ok {
			t.Errorf("missing %q in %s", k, b)
		}
	}
	if got["error"] != nil {
		t.Errorf("error should be null: %s", b)
	}
	if got["meta"].(map[string]any)["cachedAt"] != "1970-01-01T00:00:00Z" {
		t.Errorf("cachedAt: %s", b)
	}
}
