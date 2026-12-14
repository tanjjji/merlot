package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tanjjji/merlot/internal/skills"
)

func newSkill(t *testing.T, name, body string) skills.Skill {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, skills.FileName)
	content := "---\nname: " + name + "\ndescription: Test skill.\n---\n" + body
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return skills.Skill{Name: name, Description: "Test skill.", Path: path, Dir: dir}
}

func TestSkillTool_Definition(t *testing.T) {
	tool := NewSkillTool([]skills.Skill{{Name: "pdf"}, {Name: "review"}})
	if tool.Name() != "Skill" {
		t.Errorf("name = %q", tool.Name())
	}

	var schema struct {
		Type       string `json:"type"`
		Properties struct {
			Name struct {
				Type string   `json:"type"`
				Enum []string `json:"enum"`
			} `json:"name"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	if schema.Type != "object" || schema.Properties.Name.Type != "string" || !reflect.DeepEqual(schema.Required, []string{"name"}) {
		t.Errorf("unexpected schema %s", tool.InputSchema())
	}
	if !reflect.DeepEqual(schema.Properties.Name.Enum, []string{"pdf", "review"}) {
		t.Errorf("enum = %v, want the skill names", schema.Properties.Name.Enum)
	}
}

func TestSkillTool_Execute(t *testing.T) {
	pdf := newSkill(t, "pdf", "\n# PDF\n\nRun scripts/extract.py.\n")
	tool := NewSkillTool([]skills.Skill{pdf})

	t.Run("returns the body with its base directory", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"name":"pdf"}`))
		if err != nil || res.IsError {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
		want := "Base directory for this skill: " + pdf.Dir + "\nRelative paths in these instructions are relative to it.\n\n# PDF\n\nRun scripts/extract.py."
		if res.Content != want {
			t.Errorf("content =\n%s\nwant\n%s", res.Content, want)
		}
	})

	failures := []struct {
		name, input, want string
	}{
		{"unknown skill", `{"name":"docx"}`, `unknown skill "docx"; available skills: pdf`},
		{"invalid input", `{"name":`, "invalid input"},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			res, err := tool.Execute(context.Background(), []byte(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			if !res.IsError || !strings.Contains(res.Content, tc.want) {
				t.Errorf("res = %+v, want an error containing %q", res, tc.want)
			}
		})
	}

	t.Run("file removed after startup", func(t *testing.T) {
		gone := newSkill(t, "gone", "body")
		if err := os.Remove(gone.Path); err != nil {
			t.Fatal(err)
		}
		res, _ := NewSkillTool([]skills.Skill{gone}).Execute(context.Background(), []byte(`{"name":"gone"}`))
		if !res.IsError || !strings.Contains(res.Content, `reading skill "gone"`) {
			t.Errorf("res = %+v", res)
		}
	})
}

func TestSkillTool_CapsLongSkills(t *testing.T) {
	big := newSkill(t, "big", strings.Repeat("a", maxSkillBytes-1)+"é"+strings.Repeat("b", 500))
	res, err := NewSkillTool([]skills.Skill{big}).Execute(context.Background(), []byte(`{"name":"big"}`))
	if err != nil || res.IsError {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if !utf8.ValidString(res.Content) {
		t.Error("capped content is not valid UTF-8")
	}
	if !strings.HasSuffix(res.Content, "[skill truncated at 30000 bytes; read "+big.Path+" for the rest]") {
		t.Errorf("missing truncation note at the end of %q", res.Content[len(res.Content)-120:])
	}
	if strings.Contains(res.Content, "é") || strings.Contains(res.Content, "bb") {
		t.Error("expected everything past the cap to be dropped, including the rune it splits")
	}
}
