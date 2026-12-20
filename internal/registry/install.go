package registry

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

var (
	nonSlug   = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
	multiDash = regexp.MustCompile(`-{2,}`)
)

var placeholderRe = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// templater turns registry {placeholders} into ${ENV} references backed by instance env entries,
// so arguments, headers and URLs are filled from the Env editor (and may point to a vault).
type templater struct {
	env    map[string]string
	inputs *[]EnvHint
	seen   map[string]bool
}

func newTemplater(env map[string]string, inputs *[]EnvHint) *templater {
	return &templater{env: env, inputs: inputs, seen: map[string]bool{}}
}

func envName(placeholder string) string {
	return strings.ToUpper(nonSlug.ReplaceAllString(placeholder, "_"))
}

func (t *templater) apply(v string, vars map[string]Variable, context string) string {
	return placeholderRe.ReplaceAllStringFunc(v, func(m string) string {
		key := m[1 : len(m)-1]
		meta, declared := vars[key]
		if !declared && len(vars) > 0 {
			return m
		}
		name := envName(key)
		if !t.seen[name] {
			t.seen[name] = true
			if _, exists := t.env[name]; !exists {
				t.env[name] = meta.Default
			}
			desc := meta.Description
			if desc == "" {
				desc = context
			}
			*t.inputs = append(*t.inputs, EnvHint{Name: name, Description: desc, Required: meta.IsRequired, Secret: meta.IsSecret})
		}
		return "${" + name + "}"
	})
}

// SlugName derives a CodewayMCP server name from a registry name such as "io.github.org/repo-mcp".
func SlugName(registryName string) string {
	n := registryName
	if i := strings.LastIndexByte(n, '/'); i >= 0 && i < len(n)-1 {
		n = n[i+1:]
	}
	n = strings.ToLower(nonSlug.ReplaceAllString(n, "-"))
	n = strings.Trim(multiDash.ReplaceAllString(n, "-"), "-_")
	if n == "" {
		n = "mcp-server"
	}
	if len(n) > 64 {
		n = strings.Trim(n[:64], "-_")
	}
	return n
}

// BuildOptions converts the remotes and packages of a server into install options.
// Versions follow "latest": npm and pypi packages are not pinned; OCI images keep the tag
// published in the registry (images often do not publish a :latest tag).
func BuildOptions(s Server, sourceURL string) []InstallOption {
	name := SlugName(s.Name)
	desc := s.Title
	if s.Description != "" {
		desc = s.Description
	}
	out := []InstallOption{}

	for i, r := range s.Remotes {
		opt := InstallOption{
			Inputs: []EnvHint{},
			ID:     "remote-" + strconv.Itoa(i),
			Kind:   "remote",
			Label:  remoteLabel(r.Type),
		}
		var transport domain.TransportType
		switch strings.ToLower(r.Type) {
		case "streamable-http", "http":
			transport = domain.TransportStreamableHTTP
		case "sse":
			transport = domain.TransportSSE
		default:
			opt.Reason = fmt.Sprintf("transporte remoto %q não suportado", r.Type)
		}
		headers := map[string]string{}
		env := map[string]string{}
		tpl := newTemplater(env, &opt.Inputs)
		remoteURL := tpl.apply(r.URL, r.Variables, "URL")
		for _, h := range r.Headers {
			if h.Name == "" {
				continue
			}
			headers[h.Name] = tpl.apply(firstNonEmpty(h.Value, h.Default), h.Variables, h.Description)
			if h.Value == "" && h.Default == "" {
				opt.Inputs = append(opt.Inputs, EnvHint{
					Name: h.Name, Description: h.Description, Placeholder: h.Placeholder,
					Required: h.IsRequired, Secret: h.IsSecret, Header: true,
				})
			}
		}
		opt.Supported = opt.Reason == "" && strings.HasPrefix(r.URL, "http")
		if opt.Reason == "" && !opt.Supported {
			opt.Reason = "URL remota inválida"
		}
		opt.Config = domain.ServerConfig{
			Name: name, Description: desc, SourceURL: sourceURL,
			Type: transport, URL: remoteURL, Headers: nilIfEmpty(headers), Env: nilIfEmpty(env),
		}
		opt.CommandLine = remoteURL
		out = append(out, opt)
	}

	for i, p := range s.Packages {
		out = append(out, packageOption(i, p, name, desc, sourceURL))
	}
	return out
}

func packageOption(i int, p Package, name, desc, sourceURL string) InstallOption {
	kind := strings.ToLower(p.RegistryType)
	opt := InstallOption{ID: "package-" + strconv.Itoa(i), Kind: kind, Inputs: []EnvHint{}}

	transport := strings.ToLower(p.Transport.Type)
	if transport == "" {
		transport = "stdio"
	}

	env := map[string]string{}
	tpl := newTemplater(env, &opt.Inputs)
	for _, ev := range p.EnvironmentVariables {
		if ev.Name == "" {
			continue
		}
		env[ev.Name] = tpl.apply(firstNonEmpty(ev.Value, ev.Default), ev.Variables, ev.Description)
		opt.Inputs = append(opt.Inputs, EnvHint{
			Name: ev.Name, Description: ev.Description, Placeholder: ev.Placeholder,
			Required: ev.IsRequired, Secret: ev.IsSecret,
		})
	}

	var command string
	var args []string
	switch kind {
	case "npm":
		command = "npx"
		args = []string{"-y", p.Identifier + "@latest"}
		opt.Label = "npm · npx"
	case "pypi":
		command = "uvx"
		args = []string{p.Identifier + "@latest"}
		opt.Label = "PyPI · uvx"
	case "oci", "docker":
		command = "docker"
		image := p.Identifier
		if !strings.Contains(lastSegment(image), ":") && !strings.Contains(image, "@") && p.Version != "" {
			image += ":" + p.Version
		}
		args = []string{"run", "-i", "--rm"}
		opt.Label = "Docker"
		// Environment variables must be forwarded explicitly into the container.
		for _, ev := range p.EnvironmentVariables {
			if ev.Name != "" {
				args = append(args, "-e", ev.Name)
			}
		}
		args = append(args, renderArgs(p.RuntimeArguments, tpl)...)
		args = append(args, image)
	default:
		opt.Label = strings.ToUpper(kind)
		opt.Reason = fmt.Sprintf("tipo de pacote %q não suportado", p.RegistryType)
		return opt
	}
	if p.RuntimeHint != "" && kind != "oci" && kind != "docker" {
		command = p.RuntimeHint
	}
	if kind != "oci" && kind != "docker" {
		args = append(renderArgs(p.RuntimeArguments, tpl), args...)
	}
	args = append(args, renderArgs(p.PackageArguments, tpl)...)

	if transport != "stdio" {
		opt.Reason = fmt.Sprintf("o pacote expõe transporte %q: rode-o você mesmo e cadastre a URL", transport)
	}

	opt.Runtime = command
	opt.Supported = opt.Reason == ""
	opt.Config = domain.ServerConfig{
		Name: name, Description: desc, SourceURL: sourceURL,
		Type: domain.TransportStdio, Command: command, Args: args, Env: nilIfEmpty(env),
	}
	opt.CommandLine = strings.TrimSpace(command + " " + strings.Join(args, " "))
	return opt
}

// renderArgs keeps arguments that have a value (or default). Named flags without value are
// added as bare flags only when required; optional placeholders are left to the user.
func renderArgs(list []Argument, tpl *templater) []string {
	var out []string
	for _, a := range list {
		v := tpl.apply(firstNonEmpty(a.Value, a.Default), a.Variables, a.Description)
		switch strings.ToLower(a.Type) {
		case "named":
			if a.Name == "" {
				continue
			}
			if v != "" {
				out = append(out, a.Name, v)
			} else if a.IsRequired {
				out = append(out, a.Name)
			}
		default: // positional
			if v != "" {
				out = append(out, v)
			} else if a.IsRequired && a.ValueHint != "" {
				out = append(out, "<"+a.ValueHint+">")
			}
		}
	}
	return out
}

func remoteLabel(t string) string {
	switch strings.ToLower(t) {
	case "sse":
		return "Remoto · SSE"
	default:
		return "Remoto · HTTP"
	}
}

func lastSegment(image string) string {
	if i := strings.LastIndexByte(image, '/'); i >= 0 {
		return image[i+1:]
	}
	return image
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}
