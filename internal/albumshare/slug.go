package albumshare

import (
	"regexp"
	"strings"
)

var nonSlugChars = regexp.MustCompile(`[^a-z0-9_]+`)
var repeatedUnderscores = regexp.MustCompile(`_{2,}`)

func SlugifySegment(text string) string {
	text = strings.ToLower(text)
	text = strings.ReplaceAll(text, " ", "_")
	text = nonSlugChars.ReplaceAllString(text, "")
	text = repeatedUnderscores.ReplaceAllString(text, "_")
	return strings.Trim(text, "_")
}
