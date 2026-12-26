package rutrackerdb

import (
	"strings"
	"unicode"
)

// FTSQuery turns a free-text user query into an FTS5 MATCH expression.
// Tokens are AND-ed; the last token is a prefix so "матри" still hits "матрица".
func FTSQuery(q string) string {
	tokens := tokenize(q)
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for i, tok := range tokens {
		quoted := `"` + strings.ReplaceAll(tok, `"`, `""`) + `"`
		if i == len(tokens)-1 {
			quoted += "*"
		}
		parts = append(parts, quoted)
	}
	return strings.Join(parts, " AND ")
}

func tokenize(q string) []string {
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		tokens = append(tokens, b.String())
		b.Reset()
	}
	for _, r := range q {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		flush()
	}
	flush()
	return tokens
}
