package apify

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const HHKeywordLimit = 100

// HHKeywordText builds a disjunction limited to the vacancy title and description.
func HHKeywordText(phrases []string) (string, bool) {
	if len(phrases) == 0 || len(phrases) > HHKeywordLimit {
		return "", false
	}
	quoted := make([]string, 0, len(phrases))
	escaper := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	for _, phrase := range phrases {
		if strings.TrimSpace(phrase) == "" || !utf8.ValidString(phrase) ||
			utf8.RuneCountInString(phrase) > 120 || strings.IndexFunc(phrase, unicode.IsControl) >= 0 {
			return "", false
		}
		quoted = append(quoted, `"`+escaper.Replace(phrase)+`"`)
	}
	query := strings.Join(quoted, " OR ")
	return "NAME:(" + query + ") OR DESCRIPTION:(" + query + ")", true
}
