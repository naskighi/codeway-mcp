package aiextract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

const (
	maxFetchedBytes   = 256 * 1024
	maxPromptDocChars = 24000
)

// allowLoopbackForTest is only toggled in unit tests that use httptest.NewServer.
var allowLoopbackForTest bool

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	reHTMLTag     = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`[ \t]+`)
	reMultiNewln  = regexp.MustCompile(`\n{3,}`)
	reSlugClean   = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
)

// ExtractServerFromURL fetches a GitHub repo or documentation page and uses an OpenAI-compatible API
// to extract a structured domain.ServerConfig.
func ExtractServerFromURL(ctx context.Context, aiCfg domain.AIProviderConfig, pageURL string) (domain.ServerConfig, error) {
	pageURL = strings.TrimSpace(pageURL)
	parsedURL, err := url.Parse(pageURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return domain.ServerConfig{}, fmt.Errorf("URL inválida %q: informe um endereço http:// ou https://", pageURL)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(aiCfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := strings.TrimSpace(aiCfg.Model)
	if model == "" {
		return domain.ServerConfig{}, fmt.Errorf("AI_NOT_CONFIGURED: modelo de IA não configurado (defina em Ajustes ou via 'codeway-mcp ai config')")
	}
	if strings.TrimSpace(aiCfg.APIKey) == "" && !isLocalHostURL(baseURL) {
		return domain.ServerConfig{}, fmt.Errorf("AI_NOT_CONFIGURED: API Key não configurada para %s (defina em Ajustes ou via 'codeway-mcp ai config')", baseURL)
	}

	docText, err := FetchPageContent(ctx, pageURL)
	if err != nil {
		return domain.ServerConfig{}, fmt.Errorf("falha ao obter página %s: %w", pageURL, err)
	}
	if len(docText) > maxPromptDocChars {
		docText = docText[:maxPromptDocChars]
	}

	cfg, err := callOpenAICompatible(ctx, baseURL, aiCfg.APIKey, model, pageURL, docText)
	if err != nil {
		return domain.ServerConfig{}, err
	}
	cfg.SourceURL = pageURL
	return cfg, nil
}

func isLocalHostURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// FetchPageContent retrieves readable Markdown/text from a GitHub repo or general web page.
// It blocks loopback, private, and link-local destinations to prevent SSRF.
func FetchPageContent(ctx context.Context, targetURL string) (string, error) {
	if err := validateExternalURL(targetURL); err != nil {
		return "", err
	}
	client := newSafeExternalClient(20 * time.Second)

	for _, rawCandidate := range githubRawCandidates(targetURL) {
		if err := validateExternalURL(rawCandidate); err != nil {
			continue
		}
		text, status, err := httpGetText(ctx, client, rawCandidate)
		if err == nil && status >= 200 && status < 300 && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text), nil
		}
	}

	body, status, err := httpGetText(ctx, client, targetURL)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 400 {
		return "", fmt.Errorf("HTTP %d ao acessar %s", status, targetURL)
	}

	lower := strings.ToLower(body)
	if strings.Contains(lower, "<html") || strings.Contains(lower, "<body") || strings.Contains(lower, "<!doctype") {
		body = StripHTML(body)
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return "", fmt.Errorf("conteúdo vazio retornado pela página")
	}
	return body, nil
}

func httpGetText(ctx context.Context, client *http.Client, target string) (string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", "codeway-mcp/0.1 (+https://localhost)")
	req.Header.Set("Accept", "text/markdown, text/plain, text/html, */*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchedBytes))
	if err != nil {
		return "", resp.StatusCode, err
	}
	return string(data), resp.StatusCode, nil
}

func githubRawCandidates(targetURL string) []string {
	u, err := url.Parse(targetURL)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return nil
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return nil
	}
	owner, repo := parts[0], strings.TrimSuffix(parts[1], ".git")
	// https://github.com/owner/repo
	if len(parts) == 2 {
		return []string{
			fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/main/README.md", owner, repo),
			fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/master/README.md", owner, repo),
		}
	}
	// https://github.com/owner/repo/tree/<ref>/<subpath...>
	if len(parts) >= 4 && parts[2] == "tree" {
		ref := parts[3]
		sub := strings.Join(parts[4:], "/")
		if sub != "" {
			return []string{
				fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s/README.md", owner, repo, ref, sub),
				fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/README.md", owner, repo, ref),
			}
		}
		return []string{
			fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/README.md", owner, repo, ref),
		}
	}
	// https://github.com/owner/repo/blob/<ref>/<filepath...>
	if len(parts) >= 5 && parts[2] == "blob" {
		ref := parts[3]
		fp := strings.Join(parts[4:], "/")
		return []string{
			fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", owner, repo, ref, fp),
		}
	}
	return nil
}

// StripHTML converts raw HTML into clean readable plain text.
func StripHTML(raw string) string {
	clean := reScriptStyle.ReplaceAllString(raw, " ")
	for _, blockTag := range []string{"</p>", "</div>", "</li>", "</h1>", "</h2>", "</h3>", "</h4>", "<br>", "<br/>", "</tr>", "</pre>"} {
		clean = strings.ReplaceAll(clean, blockTag, "\n")
	}
	clean = reHTMLTag.ReplaceAllString(clean, " ")
	clean = html.UnescapeString(clean)
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	lines := strings.Split(clean, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimSpace(reMultiSpace.ReplaceAllString(ln, " "))
	}
	clean = strings.Join(lines, "\n")
	return strings.TrimSpace(reMultiNewln.ReplaceAllString(clean, "\n\n"))
}

func validateExternalURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("URL inválida %q: informe um endereço http:// ou https://", raw)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("URL inválida %q: host ausente", raw)
	}
	if !allowLoopbackForTest && strings.EqualFold(host, "localhost") {
		return fmt.Errorf("SSRF_BLOCKED: acesso a %q não é permitido", host)
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return fmt.Errorf("SSRF_BLOCKED: acesso ao endereço interno %q não é permitido", host)
	}
	return nil
}

func newSafeExternalClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if isBlockedIP(ipAddr.IP) {
					return nil, fmt.Errorf("SSRF_BLOCKED: acesso ao IP interno %s (%s) não é permitido", ipAddr.IP.String(), host)
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("muitos redirecionamentos")
			}
			return validateExternalURL(req.URL.String())
		},
	}
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if allowLoopbackForTest && ip.IsLoopback() {
		return false
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type extractedPayload struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Type        string            `json:"type"`
	Command     string            `json:"command"`
	Args        []string          `json:"args"`
	URL         string            `json:"url"`
	Env         map[string]string `json:"env"`
	Headers     map[string]string `json:"headers"`
}

func callOpenAICompatible(ctx context.Context, baseURL, apiKey, model, sourceURL, docText string) (domain.ServerConfig, error) {
	sysPrompt := `You extract Model Context Protocol (MCP) server configurations from documentation pages or GitHub READMEs.
Return ONLY a single valid JSON object (no markdown fences, no commentary) with this exact structure:
{
  "name": "short-slug-name",
  "description": "Concise description of what the MCP server does",
  "type": "stdio",
  "command": "npx",
  "args": ["-y", "@scope/package"],
  "url": "",
  "env": {"REQUIRED_ENV_KEY": ""},
  "headers": {}
}
Rules:
- "name" must contain only letters, digits, hyphens, or underscores (1-48 chars).
- Prefer "stdio" with npx, uvx, python, node, or docker when local command instructions exist.
- Use "streamable-http" or "sse" and fill "url" (plus "headers" if auth headers are mentioned) only for remote HTTP/SSE MCP endpoints.
- Include required environment variable names in "env" with empty string "" or example placeholder values (never invent real secrets).`

	userPrompt := fmt.Sprintf("Source URL: %s\n\nDocumentation content:\n%s", sourceURL, docText)

	reqBody, err := json.Marshal(chatRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0,
	})
	if err != nil {
		return domain.ServerConfig{}, err
	}

	endpoint := baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return domain.ServerConfig{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}

	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return domain.ServerConfig{}, fmt.Errorf("erro ao chamar API de IA (%s): %w", endpoint, err)
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode >= 400 {
		return domain.ServerConfig{}, fmt.Errorf("API de IA retornou HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}

	var parsed chatResponse
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return domain.ServerConfig{}, fmt.Errorf("resposta inválida da API de IA: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return domain.ServerConfig{}, fmt.Errorf("erro da API de IA: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return domain.ServerConfig{}, fmt.Errorf("API de IA não retornou nenhuma escolha (choices vazio)")
	}

	content := stripJSONFences(parsed.Choices[0].Message.Content)
	var ext extractedPayload
	if err := json.Unmarshal([]byte(content), &ext); err != nil {
		return domain.ServerConfig{}, fmt.Errorf("não foi possível interpretar o JSON retornado pela IA: %w", err)
	}

	slug := sanitizeSlug(ext.Name, sourceURL)
	tr := domain.TransportType(strings.ToLower(strings.TrimSpace(ext.Type)))
	if tr != domain.TransportStdio && tr != domain.TransportSSE && tr != domain.TransportStreamableHTTP {
		if strings.TrimSpace(ext.URL) != "" && strings.TrimSpace(ext.Command) == "" {
			tr = domain.TransportStreamableHTTP
		} else {
			tr = domain.TransportStdio
		}
	}

	if tr == domain.TransportStdio && strings.TrimSpace(ext.Command) == "" {
		return domain.ServerConfig{}, fmt.Errorf("a IA não encontrou um comando stdio válido nas instruções da página")
	}
	if (tr == domain.TransportSSE || tr == domain.TransportStreamableHTTP) && strings.TrimSpace(ext.URL) == "" {
		return domain.ServerConfig{}, fmt.Errorf("a IA não encontrou uma URL remota válida nas instruções da página")
	}

	return domain.ServerConfig{
		Name:        slug,
		Description: strings.TrimSpace(ext.Description),
		SourceURL:   sourceURL,
		Type:        tr,
		Command:     strings.TrimSpace(ext.Command),
		Args:        ext.Args,
		URL:         strings.TrimSpace(ext.URL),
		Env:         ext.Env,
		Headers:     ext.Headers,
		Lifecycle:   domain.LifecycleLazy,
	}, nil
}

func stripJSONFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if nl := strings.Index(s, "\n"); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	s = strings.TrimSpace(s)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

func sanitizeSlug(candidate, fallbackURL string) string {
	slug := strings.Trim(reSlugClean.ReplaceAllString(strings.ToLower(strings.TrimSpace(candidate)), "-"), "-_")
	if slug == "" {
		if u, err := url.Parse(fallbackURL); err == nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) > 0 {
				last := strings.TrimSuffix(parts[len(parts)-1], ".git")
				slug = strings.Trim(reSlugClean.ReplaceAllString(strings.ToLower(last), "-"), "-_")
			}
		}
	}
	if slug == "" {
		slug = "extracted-mcp"
	}
	if len(slug) > 48 {
		slug = slug[:48]
	}
	return slug
}
