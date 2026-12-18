package tool

import (
	"reflect"
	"testing"
)

func TestShellCommands(t *testing.T) {
	cases := []struct {
		script string
		want   []string
	}{
		{"ls -la", []string{"ls"}},
		{"git status", []string{"git"}},
		{"cd x && git push", []string{"cd", "git"}},
		{"ls | grep a; git log", []string{"ls", "grep", "git"}},
		{"FOO=1 git commit", []string{"git"}},
		{"/usr/bin/git diff", []string{"git"}},
		{"echo $(git rev-parse HEAD)", []string{"echo", "git"}},
		{"sudo -u root git push", []string{"sudo", "-u", "root", "git", "push"}},
		{`sh -c "ls && git push"`, []string{"sh", "-c", "ls", "git"}},
		{"if git diff --quiet; then echo ok; fi", []string{"git", "echo", "fi"}},
		{"", nil},
	}
	for _, c := range cases {
		if got := shellCommands(c.script); !reflect.DeepEqual(got, c.want) {
			t.Errorf("shellCommands(%q) = %v, want %v", c.script, got, c.want)
		}
	}
}

func TestBashTool_Subjects(t *testing.T) {
	b := &BashTool{}
	if got := b.Subjects([]byte(`{"command":"git status && ls"}`)); !reflect.DeepEqual(got, []string{"git", "ls"}) {
		t.Errorf("got %v", got)
	}
	if got := b.Subjects([]byte(`not json`)); got != nil {
		t.Errorf("invalid input should give no subjects, got %v", got)
	}
}
