package skills

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var parsedKeys = map[string]bool{"name": true, "description": true, "disable-model-invocation": true}

func split(content string) (header []string, body string, err error) {
	lines := strings.Split(strings.TrimPrefix(content, "\uFEFF"), "\n")
	if strings.TrimRight(lines[0], " \t\r") != "---" {
		return nil, "", errors.New("SKILL.md does not start with a --- frontmatter block")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t\r") == "---" {
			return lines[1:i], strings.TrimSpace(strings.Join(lines[i+1:], "\n")), nil
		}
	}
	return nil, "", errors.New("frontmatter block is not closed with ---")
}

func frontmatter(lines []string) (map[string]string, error) {
	meta := make(map[string]string)
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t\r")
		if line == "" || line[0] == '#' || line[0] == '-' || isIndented(line) {
			continue
		}
		key, raw, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)

		var more []string
		for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || isIndented(lines[i+1])) {
			i++
			more = append(more, strings.TrimSpace(lines[i]))
		}
		if !parsedKeys[key] {
			continue
		}
		value, err := scalar(strings.TrimSpace(raw), more)
		if err != nil {
			return nil, fmt.Errorf("frontmatter %s: %w", key, err)
		}
		meta[key] = value
	}
	return meta, nil
}

func scalar(raw string, more []string) (string, error) {
	if raw != "" && (raw[0] == '|' || raw[0] == '>') {
		return strings.TrimSpace(strings.Join(more, "\n")), nil
	}
	text := strings.TrimSpace(strings.Join(append([]string{raw}, more...), " "))

	switch {
	case strings.HasPrefix(text, `"`):
		quoted, err := strconv.QuotedPrefix(text)
		if err != nil {
			return "", errors.New("unterminated or invalid double-quoted value")
		}
		if !isComment(text[len(quoted):]) {
			return "", errors.New("unexpected text after the closing quote")
		}
		return strconv.Unquote(quoted)
	case strings.HasPrefix(text, "'"):
		end := closingSingleQuote(text)
		if end < 0 {
			return "", errors.New("unterminated single-quoted value")
		}
		if !isComment(text[end+1:]) {
			return "", errors.New("unexpected text after the closing quote")
		}
		return strings.ReplaceAll(text[1:end], "''", "'"), nil
	}
	if i := strings.Index(text, " #"); i >= 0 {
		text = text[:i]
	}
	return strings.TrimSpace(text), nil
}

func closingSingleQuote(text string) int {
	for i := 1; i < len(text); i++ {
		if text[i] != '\'' {
			continue
		}
		if i+1 < len(text) && text[i+1] == '\'' {
			i++
			continue
		}
		return i
	}
	return -1
}

func isComment(rest string) bool {
	rest = strings.TrimSpace(rest)
	return rest == "" || strings.HasPrefix(rest, "#")
}

func isIndented(line string) bool {
	return line != "" && (line[0] == ' ' || line[0] == '\t')
}
