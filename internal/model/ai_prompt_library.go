package model

const (
	MaxAIRuleFiles          = 20
	MaxAIRuleBytes          = 8 << 10
	MaxAIRulesTotalBytes    = 16 << 10
	MaxAIPromptSkills       = 20
	MaxAIPromptSkillBytes   = 8 << 10
	MaxAIPromptSkillName    = 80
	MaxAIPromptSkillSummary = 160
)

type AIRuleFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type AIPromptSkill struct {
	FileName    string `json:"fileName"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

type AIPromptLibrary struct {
	RulesDir    string          `json:"rulesDir"`
	SkillsDir   string          `json:"skillsDir"`
	Rules       []AIRuleFile    `json:"rules"`
	Skills      []AIPromptSkill `json:"skills"`
	RulesPrompt string          `json:"rulesPrompt"`
}
