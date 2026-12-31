package mishop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSeedDetailFallback(t *testing.T) {
	t.Chdir(t.TempDir())
	raw := []byte(`{"code":200}`)
	digest := Digest(raw)
	put := func(dir string, data []byte) {
		t.Helper()
		path := filepath.Join(dir, "raw")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, digest+".json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("db/seed", raw)
	t.Setenv("HOMEPILOT_COMPOSE", "")
	if _, err := RawDetail(DefaultDir, digest); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	t.Setenv("HOMEPILOT_COMPOSE", "1")
	if got, err := RawDetail(DefaultDir, digest); err != nil || string(got) != string(raw) {
		t.Fatal(err)
	}
	if _, err := RawDetail("other", digest); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	put(DefaultDir, []byte("invalid"))
	if _, err := RawDetail(DefaultDir, digest); err == nil {
		t.Fatal("must reject a corrupt local file")
	}
}
