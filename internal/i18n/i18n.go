package i18n

import (
	"embed"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

//go:embed locales/*.json
var embeddedLocales embed.FS

// LocaleInfo describes an available built-in or custom file-based locale.
type LocaleInfo struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Custom bool   `json:"custom"`
}

var (
	mu         sync.RWMutex
	activeLang = "pt-BR"
	activeDict map[string]string
)

func init() {
	activeDict = Load("", activeLang)
}

// Normalize canonicalizes common language tags like pt_BR -> pt-BR and en-US -> en.
func Normalize(lang string) string {
	s := strings.TrimSpace(lang)
	if s == "" {
		return "pt-BR"
	}
	lower := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	switch lower {
	case "pt", "pt-br":
		return "pt-BR"
	case "en", "en-us", "en-gb":
		return "en"
	default:
		return s
	}
}

// LocalesDir returns the external custom locales directory inside configDir.
func LocalesDir(configDir string) string {
	if configDir == "" {
		return ""
	}
	return filepath.Join(configDir, "locales")
}

// SetActive sets the global active dictionary for CLI and desktop tray calls.
func SetActive(configDir, lang string) {
	norm := Normalize(lang)
	dict := Load(configDir, norm)
	mu.Lock()
	activeLang = norm
	activeDict = dict
	mu.Unlock()
}

// ActiveLang returns the currently active language code.
func ActiveLang() string {
	mu.RLock()
	defer mu.RUnlock()
	return activeLang
}

// T translates a key using the active dictionary, falling back to the key itself.
func T(key string) string {
	mu.RLock()
	d := activeDict
	mu.RUnlock()
	if v, ok := d[key]; ok && v != "" {
		return v
	}
	return key
}

// Load builds a merged dictionary: built-in en -> built-in lang -> external <configDir>/locales/<lang>.json.
func Load(configDir, lang string) map[string]string {
	norm := Normalize(lang)
	out := loadEmbedded("locales/en.json")

	if norm == "pt-BR" {
		for k, v := range loadEmbedded("locales/pt-BR.json") {
			out[k] = v
		}
	}

	if configDir != "" {
		extPath := filepath.Join(LocalesDir(configDir), norm+".json")
		if raw, err := os.ReadFile(extPath); err == nil {
			var ext map[string]string
			if json.Unmarshal(raw, &ext) == nil {
				for k, v := range ext {
					if v != "" {
						out[k] = v
					}
				}
			}
		}
	}
	return out
}

// Available lists built-in locales (en, pt-BR) and any external *.json files in <configDir>/locales.
func Available(configDir string) []LocaleInfo {
	seen := map[string]LocaleInfo{
		"pt-BR": {Code: "pt-BR", Name: "Português (Brasil)", Custom: false},
		"en":    {Code: "en", Name: "English", Custom: false},
	}

	if configDir != "" {
		dir := LocalesDir(configDir)
		entries, err := os.ReadDir(dir)
		if err == nil {
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
					continue
				}
				code := strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
				norm := Normalize(code)
				name := norm
				if raw, err := os.ReadFile(filepath.Join(dir, ent.Name())); err == nil {
					var m map[string]string
					if json.Unmarshal(raw, &m) == nil && strings.TrimSpace(m["_meta.name"]) != "" {
						name = strings.TrimSpace(m["_meta.name"])
					}
				}
				_, builtIn := seen[norm]
				seen[norm] = LocaleInfo{
					Code:   norm,
					Name:   name,
					Custom: !builtIn,
				}
			}
		}
	}

	out := make([]LocaleInfo, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Custom != out[j].Custom {
			return !out[i].Custom
		}
		return out[i].Code < out[j].Code
	})
	return out
}

func loadEmbedded(path string) map[string]string {
	out := make(map[string]string)
	raw, err := embeddedLocales.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}
