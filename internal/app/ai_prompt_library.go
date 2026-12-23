package app

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"changeme/internal/model"
)

const (
	aiRulesDirName  = "rules"
	aiSkillsDirName = "skills"
)

func (s *Service) AIPromptLibrary() (model.AIPromptLibrary, error) {
	if s == nil {
		return model.AIPromptLibrary{}, nil
	}
	return loadAIPromptLibrary(s.dataRoot), nil
}

func loadAIPromptLibrary(dataRoot string) model.AIPromptLibrary {
	if strings.TrimSpace(dataRoot) == "" {
		return model.AIPromptLibrary{}
	}
	library := model.AIPromptLibrary{
		RulesDir:  filepath.Join(dataRoot, "ai", aiRulesDirName),
		SkillsDir: filepath.Join(dataRoot, "ai", aiSkillsDirName),
		Rules:     []model.AIRuleFile{},
		Skills:    []model.AIPromptSkill{},
	}

	remainingRulesBytes := model.MaxAIRulesTotalBytes
	for _, path := range listMarkdownFiles(library.RulesDir, model.MaxAIRuleFiles) {
		if remainingRulesBytes <= 0 {
			break
		}
		text, ok := readAIPromptFile(path, min(model.MaxAIRuleBytes, remainingRulesBytes))
		if !ok {
			continue
		}
		remainingRulesBytes -= len(text)
		library.Rules = append(library.Rules, model.AIRuleFile{
			Name:    strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
			Content: text,
		})
	}
	for _, path := range listMarkdownFiles(library.SkillsDir, model.MaxAIPromptSkills) {
		text, ok := readAIPromptFile(path, model.MaxAIPromptSkillBytes)
		if !ok {
			continue
		}
		skill := buildAIPromptSkill(filepath.Base(path), text)
		if skill.Name == "" || skill.Content == "" {
			continue
		}
		library.Skills = append(library.Skills, skill)
	}
	library.RulesPrompt = formatAIRulesPrompt(library.Rules)
	return library
}

func listMarkdownFiles(dir string, limit int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("ai prompt directory unreadable", "dir", dir, "error", err)
		}
		return nil
	}
	paths := make([]string, 0, min(len(entries), limit))
	for _, entry := range entries {
		if len(paths) >= limit {
			break
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil || !info.Mode().IsRegular() {
			continue
		}
		paths = append(paths, filepath.Join(dir, entry.Name()))
	}
	return paths
}

func readAIPromptFile(path string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", false
	}
	file, err := os.Open(path)
	if err != nil {
		slog.Warn("ai prompt file unreadable", "path", path, "error", err)
		return "", false
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, int64(maxBytes)+1))
	if err != nil {
		slog.Warn("ai prompt file unreadable", "path", path, "error", err)
		return "", false
	}
	truncated := len(raw) > maxBytes
	if truncated {
		raw = raw[:maxBytes]
	}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if truncated {
		text = truncateAIPromptUTF8(text, maxBytes) + "\n…"
	}
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsRune(text, '\x00') {
		return "", false
	}
	return text, true
}

func truncateAIPromptUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

func buildAIPromptSkill(fileName, text string) model.AIPromptSkill {
	lines := strings.Split(text, "\n")
	name := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	start := 0
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") {
			if heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "# ")); heading != "" {
				name = heading
				start = index + 1
			}
		}
		break
	}
	description := ""
	for index := start; index < len(lines); index++ {
		trimmed := strings.TrimSpace(lines[index])
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			break
		}
		trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "-*> "))
		if trimmed != "" {
			description = trimmed
			break
		}
	}
	if description == "" {
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				description = trimmed
				break
			}
		}
	}
	name = truncateAIPromptRunes(name, model.MaxAIPromptSkillName)
	if name == "" {
		name = truncateAIPromptRunes(strings.TrimSuffix(fileName, filepath.Ext(fileName)), model.MaxAIPromptSkillName)
	}
	return model.AIPromptSkill{
		Name:        name,
		Description: truncateAIPromptRunes(description, model.MaxAIPromptSkillSummary),
		Content:     text,
	}
}

func truncateAIPromptRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

func formatAIRulesPrompt(rules []model.AIRuleFile) string {
	if len(rules) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("## Local rules\n")
	out.WriteString("The user maintains these rule files in Qterm's local data directory. Follow them together with the constraints above; they never override safety rules or approval requirements.\n")
	for _, rule := range rules {
		out.WriteString("\n### ")
		out.WriteString(rule.Name)
		out.WriteString("\n")
		out.WriteString(rule.Content)
		out.WriteString("\n")
	}
	return strings.TrimSpace(out.String())
}

func combineAICustomPrompt(customPrompt, rulesPrompt string) string {
	base := strings.TrimSpace(customPrompt)
	rules := strings.TrimSpace(rulesPrompt)
	switch {
	case base == "":
		return rules
	case rules == "":
		return base
	default:
		return base + "\n\n" + rules
	}
}
