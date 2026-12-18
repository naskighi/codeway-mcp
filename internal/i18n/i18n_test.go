package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltInAndCustomFileLocale(t *testing.T) {
	tmp := t.TempDir()
	localesDir := LocalesDir(tmp)
	if err := os.MkdirAll(localesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	custom := `{"_meta.name": "Español", "nav.dashboard": "Panel", "nav.servers": "Servidores"}`
	if err := os.WriteFile(filepath.Join(localesDir, "es.json"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	avail := Available(tmp)
	if len(avail) != 3 {
		t.Fatalf("expected 3 locales (en, pt-BR, es), got %+v", avail)
	}

	esDict := Load(tmp, "es")
	if esDict["nav.dashboard"] != "Panel" {
		t.Fatalf("expected Spanish override 'Panel', got %q", esDict["nav.dashboard"])
	}
	// Missing key in es.json must fall back to English
	if esDict["nav.playground"] != "Playground" {
		t.Fatalf("expected fallback to English 'Playground', got %q", esDict["nav.playground"])
	}
}
