package domain

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// refTokenRe matches a single ${...} token.
var refTokenRe = regexp.MustCompile(`\$\{([^}]*)\}`)

// IsVaultRefToken reports whether the content between ${ and } is a vault reference
// (${provider:ref}). Plain ${VAR} environment references never contain a colon.
func IsVaultRefToken(inner string) bool {
	return strings.IndexByte(inner, ':') > 0
}

// ContainsVaultRef reports whether s contains at least one ${provider:ref} token.
func ContainsVaultRef(s string) bool {
	for _, m := range refTokenRe.FindAllStringSubmatch(s, -1) {
		if IsVaultRefToken(m[1]) {
			return true
		}
	}
	return false
}

// IsPureReference reports whether v is made only of ${...} tokens (no literal text).
// Such values carry no secret and may be shown in clear text.
func IsPureReference(v string) bool {
	if v == "" || !strings.Contains(v, "${") {
		return false
	}
	return strings.TrimSpace(refTokenRe.ReplaceAllString(v, "")) == ""
}

// MaskSecretValue returns v unchanged when it is empty or a pure reference; otherwise MaskedSecret.
func MaskSecretValue(v string) string {
	if v == "" || IsPureReference(v) {
		return v
	}
	return MaskedSecret
}

// ValidateSecretProviders checks provider names, types and required fields.
func ValidateSecretProviders(m map[string]SecretProviderConfig) error {
	for name, p := range m {
		if err := ValidateSlug(name); err != nil {
			return fmt.Errorf("secret provider: %w", err)
		}
		switch p.Type {
		case SecretProviderInfisical:
			u, err := url.Parse(strings.TrimSpace(p.SiteURL))
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("secret provider %q: siteUrl must be an http(s) URL", name)
			}
			if strings.TrimSpace(p.ProjectID) == "" {
				return fmt.Errorf("secret provider %q: projectId is required", name)
			}
			if strings.TrimSpace(p.ClientID) == "" || strings.TrimSpace(p.ClientSecret) == "" {
				return fmt.Errorf("secret provider %q: clientId and clientSecret are required (literal value or ${VAR})", name)
			}
			for field, v := range map[string]string{"clientId": p.ClientID, "clientSecret": p.ClientSecret} {
				if ContainsVaultRef(v) {
					return fmt.Errorf("secret provider %q: %s cannot reference a vault (only a literal value or ${VAR})", name, field)
				}
			}
		case SecretProviderExec:
			if strings.TrimSpace(p.Command) == "" {
				return fmt.Errorf("secret provider %q: command is required", name)
			}
		default:
			return fmt.Errorf("secret provider %q: unknown type %q (use %q or %q)", name, p.Type, SecretProviderInfisical, SecretProviderExec)
		}
		if p.CacheTTLSec < 0 {
			return fmt.Errorf("secret provider %q: cacheTtlSec must be >= 0", name)
		}
	}
	return nil
}

// ValidateRegistries checks registry ids, names and base URLs.
func ValidateRegistries(list []RegistryConfig) error {
	seen := make(map[string]bool, len(list))
	for _, r := range list {
		if err := ValidateSlug(r.ID); err != nil {
			return fmt.Errorf("registry: %w", err)
		}
		if seen[r.ID] {
			return fmt.Errorf("registry %q: duplicated id", r.ID)
		}
		seen[r.ID] = true
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("registry %q: name is required", r.ID)
		}
		if r.Type != "" && r.Type != RegistryTypeRegistry && r.Type != RegistryTypeCatalog {
			return fmt.Errorf("registry %q: unknown type %q", r.ID, r.Type)
		}
		u, err := url.Parse(strings.TrimSpace(r.BaseURL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("registry %q: baseUrl must be an http(s) URL", r.ID)
		}
	}
	return nil
}
