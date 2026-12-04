package lineedit

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var token = regexp.MustCompile(`(?:^|\s)(/\S*|@"[^"\n]*|@[^\s"]*)$`)

// Token is the /command or @file that is being typed, from the text before the cursor: where
// it starts and what there is of it. A command is one only at the very start of the prompt.
func Token(before string) (start int, word string, ok bool) {
	m := token.FindStringSubmatchIndex(before)
	if m == nil || before[m[2]] == '/' && m[2] > 0 {
		return 0, "", false
	}
	return utf8.RuneCountInString(before[:m[2]]), before[m[2]:], true
}

// Mention is how a prompt names a file.
func Mention(path string) string {
	if strings.ContainsAny(path, " \t") {
		return `@"` + path + `"`
	}
	return "@" + path
}
