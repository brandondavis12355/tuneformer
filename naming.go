package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var nonLabel = regexp.MustCompile(`[^a-z0-9_]+`)

// Labeler turns display names into unique, valid Terraform labels.
type Labeler struct{ used map[string]int }

// NewLabeler starts an empty label set (one per resource type).
func NewLabeler() *Labeler { return &Labeler{used: map[string]int{}} }

// Label returns a unique label for name, falling back to the Graph id when the name gives nothing usable.
func (l *Labeler) Label(name, id string) string {
	base := Sanitize(name)
	if base == "" {
		base = Sanitize("id_" + id)
	}
	l.used[base]++
	if n := l.used[base]; n > 1 {
		cand := base + "_" + strconv.Itoa(n)
		for l.used[cand] > 0 {
			n++
			cand = base + "_" + strconv.Itoa(n)
		}
		l.used[cand] = 1
		return cand
	}
	return base
}

// Sanitize lower-cases a name into letters, digits and single underscores, never starting with a digit.
func Sanitize(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r < unicode.MaxASCII {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	s := strings.Trim(nonLabel.ReplaceAllString(b.String(), "_"), "_")
	s = regexp.MustCompile(`_+`).ReplaceAllString(s, "_")
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		s = "x" + s
	}
	if len(s) > 64 {
		s = strings.TrimRight(s[:64], "_")
	}
	return s
}
