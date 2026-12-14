package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tanjjji/merlot/internal/skills"
)

const maxSkillBytes = 30_000

type SkillTool struct {
	skills map[string]skills.Skill
	names  []string
	schema json.RawMessage
}

type skillInput struct {
	Name string `json:"name"`
}

func NewSkillTool(list []skills.Skill) *SkillTool {
	t := &SkillTool{skills: make(map[string]skills.Skill, len(list))}
	for _, s := range list {
		t.skills[s.Name] = s
		t.names = append(t.names, s.Name)
	}
	t.schema, _ = json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{
				"type":        "string",
				"enum":        t.names,
				"description": "Name of the skill to load, as listed under Skills in the system prompt.",
			},
		},
		"required": []string{"name"},
	})
	return t
}

func (t *SkillTool) Name() string { return "Skill" }

func (t *SkillTool) Description() string {
	return "Load the full instructions of a skill listed under Skills in the system prompt. Call it before starting a task that matches the skill's description, then follow what it returns."
}

func (t *SkillTool) InputSchema() json.RawMessage { return t.schema }

func (t *SkillTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in skillInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	s, ok := t.skills[in.Name]
	if !ok {
		return ErrorResultf("unknown skill %q; available skills: %s", in.Name, strings.Join(t.names, ", ")), nil
	}

	body, err := s.Body()
	if err != nil {
		return ErrorResultf("reading skill %q: %v", s.Name, err), nil
	}
	if len(body) > maxSkillBytes {
		n := maxSkillBytes
		for n > 0 && !utf8.RuneStart(body[n]) {
			n--
		}
		body = body[:n] + fmt.Sprintf("\n\n[skill truncated at %d bytes; read %s for the rest]", maxSkillBytes, s.Path)
	}
	return Result{Content: fmt.Sprintf("Base directory for this skill: %s\nRelative paths in these instructions are relative to it.\n\n%s", s.Dir, body)}, nil
}
