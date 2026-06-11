// Package slugger converts names to URL-safe slugs and resolves uniqueness.
package slugger

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	nonAlphaNum = regexp.MustCompile(`[^a-z0-9]+`)
	dashes      = regexp.MustCompile(`-{2,}`)
)

// Slugify lowercases, strips accents-free non-alphanumerics, and trims dashes.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonAlphaNum.ReplaceAllString(s, "-")
	s = dashes.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "item"
	}
	return s
}

// Unique appends -2, -3, ... until exists() reports the slug is free.
// exists must return true when a slug is already taken.
func Unique(name string, exists func(slug string) bool) string {
	base := Slugify(name)
	if !exists(base) {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !exists(candidate) {
			return candidate
		}
	}
}
