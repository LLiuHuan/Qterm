package app

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"changeme/internal/errno"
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
		FileName:    strings.TrimSuffix(fileName, filepath.Ext(fileName)),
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

const (
	aiPromptKindRule        = "rule"
	aiPromptKindSkill       = "skill"
	maxAIPromptDocumentName = 80
)

func aiPromptLibraryDirForKind(dataRoot, kind string) (string, bool) {
	switch kind {
	case aiPromptKindRule:
		return filepath.Join(dataRoot, "ai", aiRulesDirName), true
	case aiPromptKindSkill:
		return filepath.Join(dataRoot, "ai", aiSkillsDirName), true
	default:
		return "", false
	}
}

func normalizeAIPromptDocumentName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if strings.HasSuffix(strings.ToLower(name), ".md") {
		name = strings.TrimSpace(name[:len(name)-3])
	}
	if name == "" || utf8.RuneCountInString(name) > maxAIPromptDocumentName ||
		strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || strings.Contains(name, "..") {
		return "", errno.New(errno.CodeInvalidArg, "ai.prompt_library.invalid_name", "")
	}
	for _, char := range name {
		if unicode.IsLetter(char) || unicode.IsDigit(char) || char == ' ' || char == '-' || char == '_' || char == '.' {
			continue
		}
		return "", errno.New(errno.CodeInvalidArg, "ai.prompt_library.invalid_name", "")
	}
	return name, nil
}

func normalizeAIPromptDocumentContent(value string) (string, error) {
	content := strings.TrimPrefix(value, "\ufeff")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.TrimSpace(content)
	if content == "" {
		return "", errno.New(errno.CodeInvalidArg, "ai.prompt_library.empty_content", "")
	}
	if strings.ContainsRune(content, '\x00') {
		return "", errno.New(errno.CodeInvalidArg, "ai.prompt_library.invalid_content", "")
	}
	return content, nil
}

func (s *Service) AIPromptSaveDocument(kind, name, content string) (model.AIPromptLibrary, error) {
	if s == nil || strings.TrimSpace(s.dataRoot) == "" {
		return model.AIPromptLibrary{}, errno.New(errno.CodeStoreFailed, "ai.prompt_library.save_failed", "")
	}
	dir, ok := aiPromptLibraryDirForKind(s.dataRoot, kind)
	if !ok {
		return model.AIPromptLibrary{}, errno.New(errno.CodeInvalidArg, "ai.prompt_library.invalid_kind", "")
	}
	cleanName, err := normalizeAIPromptDocumentName(name)
	if err != nil {
		return model.AIPromptLibrary{}, err
	}
	cleanContent, err := normalizeAIPromptDocumentContent(content)
	if err != nil {
		return model.AIPromptLibrary{}, err
	}
	maxBytes := model.MaxAIRuleBytes
	if kind == aiPromptKindSkill {
		maxBytes = model.MaxAIPromptSkillBytes
	}
	if len(cleanContent) > maxBytes {
		return model.AIPromptLibrary{}, errno.New(errno.CodeInvalidArg, "ai.prompt_library.too_large", "")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		slog.Warn("ai prompt directory create failed", "dir", dir, "error", err)
		return model.AIPromptLibrary{}, errno.New(errno.CodeStoreFailed, "ai.prompt_library.save_failed", "")
	}
	existing := listMarkdownFiles(dir, 1<<20)
	others := 0
	rulesTotal := 0
	reusePath := ""
	for _, path := range existing {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if strings.EqualFold(name, cleanName) {

			reusePath = path
			continue
		}
		others++
		if kind == aiPromptKindRule {
			if raw, readErr := os.ReadFile(path); readErr == nil {
				rulesTotal += len(raw)
			}
		}
	}
	if kind == aiPromptKindRule {
		if others >= model.MaxAIRuleFiles {
			return model.AIPromptLibrary{}, errno.New(errno.CodeInvalidArg, "ai.prompt_library.too_many_files", "")
		}
		if rulesTotal+len(cleanContent) > model.MaxAIRulesTotalBytes {
			return model.AIPromptLibrary{}, errno.New(errno.CodeInvalidArg, "ai.prompt_library.too_large", "")
		}
	} else if others >= model.MaxAIPromptSkills {
		return model.AIPromptLibrary{}, errno.New(errno.CodeInvalidArg, "ai.prompt_library.too_many_files", "")
	}
	path := reusePath
	if path == "" {
		path = filepath.Join(dir, cleanName+".md")
	}
	if err := os.WriteFile(path, []byte(cleanContent), 0o600); err != nil {
		slog.Warn("ai prompt file write failed", "path", path, "error", err)
		return model.AIPromptLibrary{}, errno.New(errno.CodeStoreFailed, "ai.prompt_library.save_failed", "")
	}
	return s.AIPromptLibrary()
}

func (s *Service) AIPromptDeleteDocument(kind, name string) (model.AIPromptLibrary, error) {
	if s == nil || strings.TrimSpace(s.dataRoot) == "" {
		return model.AIPromptLibrary{}, errno.New(errno.CodeStoreFailed, "ai.prompt_library.delete_failed", "")
	}
	dir, ok := aiPromptLibraryDirForKind(s.dataRoot, kind)
	if !ok {
		return model.AIPromptLibrary{}, errno.New(errno.CodeInvalidArg, "ai.prompt_library.invalid_kind", "")
	}
	cleanName, err := normalizeAIPromptDocumentName(name)
	if err != nil {
		return model.AIPromptLibrary{}, err
	}
	path := filepath.Join(dir, cleanName+".md")
	if _, statErr := os.Stat(path); statErr != nil {
		if os.IsNotExist(statErr) {
			return model.AIPromptLibrary{}, errno.New(errno.CodeNotFound, "ai.prompt_library.not_found", "")
		}
		slog.Warn("ai prompt file stat failed", "path", path, "error", statErr)
		return model.AIPromptLibrary{}, errno.New(errno.CodeStoreFailed, "ai.prompt_library.delete_failed", "")
	}
	if err := os.Remove(path); err != nil {
		slog.Warn("ai prompt file delete failed", "path", path, "error", err)
		return model.AIPromptLibrary{}, errno.New(errno.CodeStoreFailed, "ai.prompt_library.delete_failed", "")
	}
	return s.AIPromptLibrary()
}
