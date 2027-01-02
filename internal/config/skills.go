package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/naskighi/codeway-mcp/internal/domain"
	"gopkg.in/yaml.v3"
)

type skillFrontmatter struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	SourceURL   string   `yaml:"sourceUrl,omitempty"`
	Profiles    []string `yaml:"profiles,omitempty"`
	Tags        []string `yaml:"tags,omitempty"`
	Status      string   `yaml:"status,omitempty"`
	UpdatedAt   string   `yaml:"updatedAt,omitempty"`
}

func (s *Store) skillsDir() string {
	return filepath.Join(s.dir, "skills")
}

func (s *Store) loadSkills() error {
	root := s.skillsDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			s.mu.Lock()
			s.skills = nil
			s.mu.Unlock()
			return nil
		}
		return err
	}
	var out []domain.Skill
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		name := ent.Name()
		if domain.ValidateSlug(name) != nil {
			continue
		}
		skillPath := filepath.Join(root, name, "SKILL.md")
		raw, err := os.ReadFile(skillPath)
		if err != nil {
			continue
		}
		sk := ParseSkillMarkdown(name, string(raw))
		if _, err := os.Stat(filepath.Join(root, name, "SKILL.prev.md")); err == nil {
			sk.HasPrev = true
		}
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	s.mu.Lock()
	s.skills = out
	s.mu.Unlock()
	return nil
}

// ParseSkillMarkdown parses a SKILL.md document with optional YAML frontmatter.
func ParseSkillMarkdown(fallbackName, raw string) domain.Skill {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	sk := domain.Skill{
		Name:    fallbackName,
		Content: strings.TrimSpace(normalized),
		Raw:     raw,
		Status:  "active",
	}
	if strings.HasPrefix(normalized, "---\n") {
		rest := normalized[4:]
		if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
			fmRaw := rest[:idx]
			body := rest[idx+5:]
			var fm skillFrontmatter
			if err := yaml.Unmarshal([]byte(fmRaw), &fm); err == nil {
				if strings.TrimSpace(fm.Name) != "" && domain.ValidateSlug(strings.TrimSpace(fm.Name)) == nil {
					sk.Name = strings.TrimSpace(fm.Name)
				}
				sk.Description = strings.TrimSpace(fm.Description)
				sk.SourceURL = strings.TrimSpace(fm.SourceURL)
				sk.Profiles = fm.Profiles
				sk.Tags = fm.Tags
				if fm.Status == "draft" || fm.Status == "active" {
					sk.Status = fm.Status
				}
				if fm.UpdatedAt != "" {
					if t, err := time.Parse(time.RFC3339, fm.UpdatedAt); err == nil {
						sk.UpdatedAt = t
					}
				}
				sk.Content = strings.TrimSpace(body)
			}
		}
	}
	return sk
}

// FormatSkillMarkdown serializes a Skill into canonical SKILL.md with YAML frontmatter.
func FormatSkillMarkdown(sk domain.Skill) (string, error) {
	status := sk.Status
	if status != "draft" && status != "active" {
		status = "active"
	}
	updated := sk.UpdatedAt
	if updated.IsZero() {
		updated = time.Now().UTC()
	}
	fm := skillFrontmatter{
		Name:        sk.Name,
		Description: strings.TrimSpace(sk.Description),
		SourceURL:   strings.TrimSpace(sk.SourceURL),
		Profiles:    sk.Profiles,
		Tags:        sk.Tags,
		Status:      status,
		UpdatedAt:   updated.UTC().Format(time.RFC3339),
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(fm); err != nil {
		return "", err
	}
	_ = enc.Close()

	body := strings.TrimSpace(sk.Content)
	return fmt.Sprintf("---\n%s---\n\n%s\n", buf.String(), body), nil
}

// GetSkills returns all loaded skills.
func (s *Store) GetSkills() []domain.Skill {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Skill, len(s.skills))
	copy(out, s.skills)
	return out
}

// GetSkill returns a single skill by slug.
func (s *Store) GetSkill(name string) (domain.Skill, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sk := range s.skills {
		if sk.Name == name {
			return sk, true
		}
	}
	return domain.Skill{}, false
}

// SaveSkill writes data-dir/skills/<name>/SKILL.md atomically, keeping SKILL.prev.md for rollback.
func (s *Store) SaveSkill(sk domain.Skill) (domain.Skill, error) {
	if err := domain.ValidateSlug(sk.Name); err != nil {
		return domain.Skill{}, err
	}
	if sk.Status != "draft" && sk.Status != "active" {
		sk.Status = "active"
	}
	sk.UpdatedAt = time.Now().UTC()
	raw, err := FormatSkillMarkdown(sk)
	if err != nil {
		return domain.Skill{}, err
	}
	sk.Raw = raw

	skillDir := filepath.Join(s.skillsDir(), sk.Name)
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		return domain.Skill{}, err
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	prevPath := filepath.Join(skillDir, "SKILL.prev.md")

	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, err := os.ReadFile(skillPath); err == nil {
		_ = os.WriteFile(prevPath, existing, 0o600)
		sk.HasPrev = true
	}
	if err := s.atomicWrite(skillPath, []byte(raw)); err != nil {
		return domain.Skill{}, err
	}
	replaced := false
	for i := range s.skills {
		if s.skills[i].Name == sk.Name {
			s.skills[i] = sk
			replaced = true
			break
		}
	}
	if !replaced {
		s.skills = append(s.skills, sk)
		sort.Slice(s.skills, func(i, j int) bool { return s.skills[i].Name < s.skills[j].Name })
	}
	return sk, nil
}

// DeleteSkill removes data-dir/skills/<name>/.
func (s *Store) DeleteSkill(name string) error {
	if err := domain.ValidateSlug(name); err != nil {
		return err
	}
	skillDir := filepath.Join(s.skillsDir(), name)
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	next := make([]domain.Skill, 0, len(s.skills))
	for _, sk := range s.skills {
		if sk.Name == name {
			found = true
			continue
		}
		next = append(next, sk)
	}
	if !found {
		return fmt.Errorf("skill %q not found", name)
	}
	if err := os.RemoveAll(skillDir); err != nil {
		return err
	}
	s.skills = next
	return nil
}

// RestorePrevSkill restores SKILL.prev.md over SKILL.md for rollback.
func (s *Store) RestorePrevSkill(name string) (domain.Skill, error) {
	if err := domain.ValidateSlug(name); err != nil {
		return domain.Skill{}, err
	}
	skillDir := filepath.Join(s.skillsDir(), name)
	prevPath := filepath.Join(skillDir, "SKILL.prev.md")
	prevRaw, err := os.ReadFile(prevPath)
	if err != nil {
		return domain.Skill{}, fmt.Errorf("no previous version available for skill %q", name)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.atomicWrite(skillPath, prevRaw); err != nil {
		return domain.Skill{}, err
	}
	sk := ParseSkillMarkdown(name, string(prevRaw))
	sk.HasPrev = true
	for i := range s.skills {
		if s.skills[i].Name == name {
			s.skills[i] = sk
			break
		}
	}
	return sk, nil
}
