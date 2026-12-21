package domain

import "testing"

func TestMaskAndMergeServerSecrets(t *testing.T) {
	orig := ServerConfig{
		Name:    "db",
		Command: "npx",
		Env:     map[string]string{"DB_PASS": "s3cr3t", "EMPTY": ""},
		Headers: map[string]string{"Authorization": "Bearer tok123"},
		OAuth: &OAuthConfig{
			Enabled:      true,
			ClientID:     "cid",
			ClientSecret: "csec",
			AccessToken:  "atoken",
			RefreshToken: "rtoken",
		},
		Instances: []InstanceConfig{
			{
				Name:    "prod",
				Env:     map[string]string{"API_KEY": "inst-secret"},
				Headers: map[string]string{"X-Token": "hdr-secret"},
				OAuth: &OAuthConfig{
					Enabled:     true,
					AccessToken: "inst-access",
				},
			},
		},
	}

	masked := MaskServerConfig(orig)
	if masked.Env["DB_PASS"] != MaskedSecret || masked.Env["EMPTY"] != "" {
		t.Fatalf("unexpected masked Env: %+v", masked.Env)
	}
	if masked.Headers["Authorization"] != MaskedSecret {
		t.Fatalf("unexpected masked Headers: %+v", masked.Headers)
	}
	if masked.OAuth.ClientSecret != MaskedSecret || masked.OAuth.AccessToken != MaskedSecret || masked.OAuth.RefreshToken != MaskedSecret || masked.OAuth.ClientID != "cid" {
		t.Fatalf("unexpected masked OAuth: %+v", masked.OAuth)
	}
	if masked.Instances[0].Env["API_KEY"] != MaskedSecret || masked.Instances[0].Headers["X-Token"] != MaskedSecret || masked.Instances[0].OAuth.AccessToken != MaskedSecret {
		t.Fatalf("unexpected masked instance: %+v", masked.Instances[0])
	}
	// Original must remain untouched
	if orig.Env["DB_PASS"] != "s3cr3t" || orig.OAuth.AccessToken != "atoken" {
		t.Fatalf("original struct mutated")
	}

	// Simulate edit keeping MaskedSecret for DB_PASS and updating Authorization
	edited := MaskServerConfig(orig)
	edited.Description = "updated"
	edited.Headers["Authorization"] = "Bearer new-tok"
	merged := MergeMaskedServerSecrets(edited, orig)
	if merged.Env["DB_PASS"] != "s3cr3t" {
		t.Fatalf("expected DB_PASS preserved, got %q", merged.Env["DB_PASS"])
	}
	if merged.Headers["Authorization"] != "Bearer new-tok" {
		t.Fatalf("expected Authorization updated, got %q", merged.Headers["Authorization"])
	}
	if merged.OAuth.AccessToken != "atoken" || merged.Instances[0].Env["API_KEY"] != "inst-secret" {
		t.Fatalf("expected OAuth/instance secrets preserved, got %+v / %+v", merged.OAuth, merged.Instances[0])
	}
}

func TestMaskPublicEnv(t *testing.T) {
	srv := ServerConfig{
		Name:      "mssql",
		Env:       map[string]string{"SERVER_NAME": "db.local", "PASSWORD": "pw"},
		PublicEnv: []string{"SERVER_NAME"},
		Instances: []InstanceConfig{
			{
				Name:      "fin",
				Env:       map[string]string{"DATABASE_NAME": "financas", "PASSWORD": "pw2"},
				PublicEnv: []string{"DATABASE_NAME"},
			},
		},
	}
	masked := MaskServerConfig(srv)
	if masked.Env["SERVER_NAME"] != "db.local" || masked.Env["PASSWORD"] != MaskedSecret {
		t.Fatalf("unexpected server masked env: %+v", masked.Env)
	}
	if masked.Instances[0].Env["DATABASE_NAME"] != "financas" || masked.Instances[0].Env["PASSWORD"] != MaskedSecret {
		t.Fatalf("unexpected instance masked env: %+v", masked.Instances[0].Env)
	}
}
