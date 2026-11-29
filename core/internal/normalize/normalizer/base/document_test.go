// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package base

import (
	"strings"
	"testing"
)

// SkipFrontmatter reconoce los delimitadores como FrontMatterParser: una
// fuente con CRLF tiene "---\r" en sus líneas.
func TestSkipFrontmatter(t *testing.T) {
	for src, want := range map[string]int{
		"---\ntitle: T\n---\n# S":         3,
		"---\r\ntitle: T\r\n---\r\n# S\r": 3,
		"---  \ntitle: T\n---\t\n# S":     3,
		"# S\n---\nx\n---":                0,
		"---\ntitle: T\n":                 0,
	} {
		if got := NewDocumentAnalyzer().SkipFrontmatter(strings.Split(src, "\n")); got != want {
			t.Errorf("SkipFrontmatter(%q) = %d, want %d", src, got, want)
		}
	}
}
