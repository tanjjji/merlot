package tool

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

type Subjecter interface {
	Subjects(input json.RawMessage) []string
}

var commandWrappers = map[string]bool{
	"sudo": true, "doas": true, "env": true, "command": true, "exec": true,
	"time": true, "nohup": true, "nice": true, "xargs": true, "builtin": true,
	"eval": true, "sh": true, "bash": true, "zsh": true, "dash": true,
}

var shellKeywords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "do": true,
	"while": true, "until": true, "!": true,
}

func shellCommands(script string) []string {
	segments := strings.FieldsFunc(script, func(r rune) bool {
		return strings.ContainsRune(";&|\n()`{}", r)
	})

	var names []string
	for _, segment := range segments {
		wrapped := false
		for _, word := range strings.Fields(segment) {
			word = strings.Trim(word, `"'$`)
			if word == "" || (!wrapped && (strings.HasPrefix(word, "-") || isAssignment(word))) {
				continue
			}
			if !wrapped && shellKeywords[word] {
				continue
			}
			name := filepath.Base(word)
			names = append(names, name)
			if !wrapped && !commandWrappers[name] {
				break
			}
			wrapped = true
		}
	}
	return names
}

func isAssignment(word string) bool {
	i := strings.IndexByte(word, '=')
	return i > 0 && !strings.ContainsRune(word[:i], '/')
}
