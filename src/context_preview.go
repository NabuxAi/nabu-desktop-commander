package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func compactResult(r Result, budget int) string {
	if budget <= 0 {
		return ""
	}

	var out strings.Builder
	appendText := func(s string) bool {
		remaining := budget - out.Len()
		if len(s) <= remaining {
			out.WriteString(s)
			return out.Len() < budget
		}
		for remaining > 0 && !utf8.RuneStart(s[remaining]) {
			remaining--
		}
		out.WriteString(s[:remaining])
		return false
	}

	if !appendText(fmt.Sprintf("exit=%d truncated=%t", r.ExitCode, r.Truncated)) {
		return out.String()
	}

	seen := make(map[string]struct{})
	var priority, normal []string
	for _, source := range []string{r.Error, r.Stderr, r.Stdout} {
		for _, line := range strings.Split(source, "\n") {
			line = strings.TrimSpace(strings.ToValidUTF8(line, "\uFFFD"))
			if line == "" {
				continue
			}
			if _, ok := seen[line]; ok {
				continue
			}
			seen[line] = struct{}{}
			lower := strings.ToLower(line)
			if strings.Contains(lower, "error") ||
				strings.Contains(lower, "fail") ||
				strings.Contains(lower, "fatal") ||
				strings.Contains(lower, "panic") {
				priority = append(priority, line)
			} else {
				normal = append(normal, line)
			}
		}
	}

	for _, lines := range [][]string{priority, normal} {
		for _, line := range lines {
			if !appendText("\n") || !appendText(line) {
				return out.String()
			}
		}
	}
	return out.String()
}
