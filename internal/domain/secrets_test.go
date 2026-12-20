package domain

import "testing"

func TestPureReferenceAndMask(t *testing.T) {
	for _, v := range []string{"${VAR}", "${infisical:/a/B}", "${A}${B}"} {
		if !IsPureReference(v) || MaskSecretValue(v) != v {
			t.Errorf("%q should be shown in clear", v)
		}
	}
	for _, v := range []string{"literal", "Bearer ${infisical:/a/B}", "p${X}"} {
		if IsPureReference(v) || MaskSecretValue(v) != MaskedSecret {
			t.Errorf("%q should be masked", v)
		}
	}
	if MaskSecretValue("") != "" {
		t.Error("empty must stay empty")
	}
}

func TestContainsVaultRef(t *testing.T) {
	if ContainsVaultRef("${PLAIN}") || !ContainsVaultRef("x ${op:vault/item}") {
		t.Error("vault ref detection wrong")
	}
}

func TestValidateSecretProviders(t *testing.T) {
	ok := SecretProviderConfig{Type: SecretProviderInfisical, SiteURL: "https://s.example.com", ProjectID: "p", ClientID: "${ID}", ClientSecret: "literal"}
	if err := ValidateSecretProviders(map[string]SecretProviderConfig{"infisical": ok}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	circular := ok
	circular.ClientSecret = "${other:/a/B}"
	cases := map[string]SecretProviderConfig{
		"circular": circular,
		"nosite":   {Type: SecretProviderInfisical, ProjectID: "p", ClientID: "a", ClientSecret: "b"},
		"nocmd":    {Type: SecretProviderExec},
		"type":     {Type: "vault"},
	}
	for name, c := range cases {
		if err := ValidateSecretProviders(map[string]SecretProviderConfig{"p1": c}); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if err := ValidateSecretProviders(map[string]SecretProviderConfig{"bad name": ok}); err == nil {
		t.Error("invalid provider name must fail")
	}
}
