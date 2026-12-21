package domain

// MaskedSecret is returned instead of plaintext credentials over HTTP or self-admin tools.
const MaskedSecret = "••••••••"

// MaskServers returns a deep-cloned slice of ServerConfig with sensitive values masked.
func MaskServers(servers []ServerConfig) []ServerConfig {
	out := make([]ServerConfig, len(servers))
	for i, srv := range servers {
		out[i] = MaskServerConfig(srv)
	}
	return out
}

// MaskServerConfig returns a copy of srv with Env, Headers, and OAuth secrets masked.
// Keys listed in srv.PublicEnv are left unmasked.
func MaskServerConfig(srv ServerConfig) ServerConfig {
	cp := srv
	cp.Args = append([]string(nil), srv.Args...)
	cp.PublicEnv = append([]string(nil), srv.PublicEnv...)
	cp.Env = maskMap(srv.Env, srv.PublicEnv)
	cp.Headers = maskMap(srv.Headers, nil)
	cp.OAuth = maskOAuth(srv.OAuth)
	if len(srv.Instances) > 0 {
		cp.Instances = make([]InstanceConfig, len(srv.Instances))
		for i, inst := range srv.Instances {
			cp.Instances[i] = MaskInstanceConfig(inst)
		}
	}
	return cp
}

// MaskInstanceConfig returns a copy of inst with Env, Headers, and OAuth secrets masked.
// Keys listed in inst.PublicEnv are left unmasked.
func MaskInstanceConfig(inst InstanceConfig) InstanceConfig {
	cp := inst
	cp.Args = append([]string(nil), inst.Args...)
	cp.PublicEnv = append([]string(nil), inst.PublicEnv...)
	cp.Env = maskMap(inst.Env, inst.PublicEnv)
	cp.Headers = maskMap(inst.Headers, nil)
	cp.OAuth = maskOAuth(inst.OAuth)
	return cp
}

// MergeMaskedServerSecrets restores any MaskedSecret placeholders in incoming from existing.
func MergeMaskedServerSecrets(incoming, existing ServerConfig) ServerConfig {
	incoming.Env = mergeMaskedMap(incoming.Env, existing.Env)
	incoming.Headers = mergeMaskedMap(incoming.Headers, existing.Headers)
	incoming.OAuth = mergeMaskedOAuth(incoming.OAuth, existing.OAuth)

	if len(incoming.Instances) > 0 && len(existing.Instances) > 0 {
		byName := make(map[string]InstanceConfig, len(existing.Instances))
		for _, inst := range existing.Instances {
			byName[inst.Name] = inst
		}
		for i, inst := range incoming.Instances {
			if prev, ok := byName[inst.Name]; ok {
				incoming.Instances[i] = MergeMaskedInstanceSecrets(inst, prev)
			}
		}
	}
	return incoming
}

// MergeMaskedInstanceSecrets restores any MaskedSecret placeholders in incoming from existing.
func MergeMaskedInstanceSecrets(incoming, existing InstanceConfig) InstanceConfig {
	incoming.Env = mergeMaskedMap(incoming.Env, existing.Env)
	incoming.Headers = mergeMaskedMap(incoming.Headers, existing.Headers)
	incoming.OAuth = mergeMaskedOAuth(incoming.OAuth, existing.OAuth)
	return incoming
}

func maskMap(m map[string]string, publicKeys []string) map[string]string {
	if m == nil {
		return nil
	}
	var pub map[string]bool
	if len(publicKeys) > 0 {
		pub = make(map[string]bool, len(publicKeys))
		for _, k := range publicKeys {
			pub[k] = true
		}
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if pub[k] {
			out[k] = v
			continue
		}
		out[k] = MaskSecretValue(v)
	}
	return out
}

func mergeMaskedMap(incoming, existing map[string]string) map[string]string {
	if incoming == nil {
		return nil
	}
	out := make(map[string]string, len(incoming))
	for k, v := range incoming {
		if v == MaskedSecret {
			if prev, ok := existing[k]; ok {
				out[k] = prev
				continue
			}
		}
		out[k] = v
	}
	return out
}

func maskOAuth(oa *OAuthConfig) *OAuthConfig {
	if oa == nil {
		return nil
	}
	cp := *oa
	if cp.ClientSecret != "" {
		cp.ClientSecret = MaskedSecret
	}
	if cp.AccessToken != "" {
		cp.AccessToken = MaskedSecret
	}
	if cp.RefreshToken != "" {
		cp.RefreshToken = MaskedSecret
	}
	return &cp
}

func mergeMaskedOAuth(incoming, existing *OAuthConfig) *OAuthConfig {
	if incoming == nil {
		return nil
	}
	cp := *incoming
	if existing != nil {
		if cp.ClientSecret == MaskedSecret {
			cp.ClientSecret = existing.ClientSecret
		}
		if cp.AccessToken == MaskedSecret {
			cp.AccessToken = existing.AccessToken
		}
		if cp.RefreshToken == MaskedSecret {
			cp.RefreshToken = existing.RefreshToken
		}
	}
	return &cp
}

// MaskProfile returns a copy of p with TokenHash stripped and HasToken populated.
func MaskProfile(p Profile) Profile {
	cp := p
	cp.HasToken = p.TokenHash != ""
	cp.TokenHash = ""
	return cp
}

// MaskProfiles returns a slice of profiles with TokenHash stripped and HasToken populated.
func MaskProfiles(profiles []Profile) []Profile {
	out := make([]Profile, len(profiles))
	for i, p := range profiles {
		out[i] = MaskProfile(p)
	}
	return out
}
