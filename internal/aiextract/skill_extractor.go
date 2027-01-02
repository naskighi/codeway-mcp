package aiextract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
)

type extractedSkillPayload struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Content     string   `json:"content"`
}

// ExtractSkillFromURL fetches a documentation page, GitHub README, or raw SKILL.md and uses an
// OpenAI-compatible API to produce a structured domain.Skill playbook.
func ExtractSkillFromURL(ctx context.Context, aiCfg domain.AIProviderConfig, pageURL string) (domain.Skill, error) {
	pageURL = strings.TrimSpace(pageURL)
	parsedURL, err := url.Parse(pageURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return domain.Skill{}, fmt.Errorf("URL inválida %q: informe um endereço http:// ou https://", pageURL)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(aiCfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := strings.TrimSpace(aiCfg.Model)
	if model == "" {
		return domain.Skill{}, fmt.Errorf("AI_NOT_CONFIGURED: modelo de IA não configurado (defina em Ajustes ou via 'codeway-mcp ai config')")
	}
	if strings.TrimSpace(aiCfg.APIKey) == "" && !isLocalHostURL(baseURL) {
		return domain.Skill{}, fmt.Errorf("AI_NOT_CONFIGURED: API Key não configurada para %s (defina em Ajustes ou via 'codeway-mcp ai config')", baseURL)
	}

	docText, err := FetchPageContent(ctx, pageURL)
	if err != nil {
		return domain.Skill{}, fmt.Errorf("falha ao obter página %s: %w", pageURL, err)
	}
	if len(docText) > maxPromptDocChars {
		docText = docText[:maxPromptDocChars]
	}

	sysPrompt := `You create reusable AI agent Skills (SKILL.md playbooks) from documentation pages, GitHub READMEs, or existing skill files.
Return ONLY a single valid JSON object (no markdown fences around the JSON, no extra commentary) with this exact structure:
{
  "name": "short-slug-name",
  "description": "One-sentence description of when and why an agent should use this skill",
  "tags": ["tag1", "tag2"],
  "content": "# Skill Title\n\nConcise, actionable Markdown instructions..."
}
Rules:
- "name" must contain only letters, digits, hyphens, or underscores (1-48 chars).
- "content" must be clean Markdown (without YAML frontmatter) distilled into practical steps, conventions, edge cases, and examples.
- Never invent secrets, tokens, or credentials.
- Write in the same language as the source document (or Portuguese/English matching the source).`

	userPrompt := fmt.Sprintf("Source URL: %s\n\nDocument content:\n%s", pageURL, docText)

	reqBody, err := json.Marshal(chatRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0.2,
	})
	if err != nil {
		return domain.Skill{}, err
	}

	endpoint := baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return domain.Skill{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(aiCfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(aiCfg.APIKey))
	}

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return domain.Skill{}, fmt.Errorf("erro ao chamar API de IA (%s): %w", endpoint, err)
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode >= 400 {
		return domain.Skill{}, fmt.Errorf("API de IA retornou HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}

	var parsed chatResponse
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return domain.Skill{}, fmt.Errorf("resposta inválida da API de IA: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return domain.Skill{}, fmt.Errorf("erro da API de IA: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return domain.Skill{}, fmt.Errorf("API de IA não retornou nenhuma escolha (choices vazio)")
	}

	content := stripJSONFences(parsed.Choices[0].Message.Content)
	var ext extractedSkillPayload
	if err := json.Unmarshal([]byte(content), &ext); err != nil {
		return domain.Skill{}, fmt.Errorf("não foi possível interpretar o JSON retornado pela IA: %w", err)
	}
	if strings.TrimSpace(ext.Content) == "" {
		return domain.Skill{}, fmt.Errorf("a IA não gerou conteúdo Markdown válido para a skill")
	}

	return domain.Skill{
		Name:        sanitizeSlug(ext.Name, pageURL),
		Description: strings.TrimSpace(ext.Description),
		SourceURL:   pageURL,
		Tags:        ext.Tags,
		Content:     strings.TrimSpace(ext.Content),
		Status:      "active",
	}, nil
}
