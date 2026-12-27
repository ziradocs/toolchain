// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package include

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Un comentario no pasa del archivo donde abre.
func TestExpandWithOptions_CommentsStayInTheirFile(t *testing.T) {
	const strict = "---\nmode: strict\n---\n"
	for _, c := range []struct {
		name, root string
		files      map[string]string
		want       string
	}{
		{"abre en el incluido", "a\n\n@include x\n\nmedio\n\n<!-- c -->\nfin", map[string]string{"x": "uno\n\n<!-- nota\n\ndos"},
			"a\n\nuno\n\n\\<!-- nota\n\ndos\n\nmedio\n\n<!-- c -->\nfin"},
		{"abre en uno y cierra en otro", "@include x\n\n@include y\n", map[string]string{"x": "<!-- a", "y": "b -->"}, "\\<!-- a\n\nb -->\n"},
		{"abre en el raíz", "<!-- a\n\n@include x\n\nb", map[string]string{"x": "c --> d"}, "\\<!-- a\n\nc --> d\n\nb"},
		{"a media línea", "uno <!-- a\n@include x\nb", map[string]string{"x": "c --> d"}, "uno \\<!-- a\nc --> d\nb"},
		{"varios en una línea", "@include x\n-->", map[string]string{"x": "<!-- a <!-- b `<!--`"}, "\\<!-- a \\<!-- b `<!--`\n-->"},
		{"el raíz comenta el incluido", "<!--\n@include x\n-->\nb --> c", map[string]string{"x": "A --> B\n<!-- d -->"},
			"<!--\nA --\\> B\n<!-- d --\\>\n-->\nb --> c"},
		{"el mismo archivo dos veces", "@include x\n\n@include x", map[string]string{"x": "b -->\n\n<!-- a"}, "b -->\n\n\\<!-- a\n\nb -->\n\n<!-- a"},

		// Lo que no cruza queda como está escrito.
		{"cierra en su archivo", "@include x\n-->", map[string]string{"x": "<!-- a\n\nb -->"}, "<!-- a\n\nb -->\n-->"},
		{"no cierra en ninguno", "@include x\n", map[string]string{"x": "<!-- a"}, "<!-- a\n"},
		{"otro párrafo", "uno <!-- a\n\n@include x", map[string]string{"x": "c -->"}, "uno <!-- a\n\nc -->"},
		{"código", "@include x\n\nb -->", map[string]string{"x": "```html\n<!-- a\n```\n\n`<!--`"}, "```html\n<!-- a\n```\n\n`<!--`\n\nb -->"},
		{"código strict", strict + "SECTION \"a\"\n@include x\n  TEXT\n    b -->", map[string]string{"x": "  CODE html\n    <!-- a"},
			strict + "SECTION \"a\"\n  CODE html\n    <!-- a\n  TEXT\n    b -->"},
		{"otra sección strict", strict + "SECTION \"a\"\n  TEXT\n    <!--\n@include x\n    -->", map[string]string{"x": "SECTION \"b\"\n  TEXT\n    c --> d"},
			strict + "SECTION \"a\"\n  TEXT\n    <!--\nSECTION \"b\"\n  TEXT\n    c --> d\n    -->"},
		{"frontmatter", "---\ntitle: \"<!-- a\"\n---\n@include x", map[string]string{"x": "b -->"}, "---\ntitle: \"<!-- a\"\n---\nb -->"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range c.files {
				if err := os.WriteFile(dir+"/"+name, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := ExpandWithOptions(c.root, dir, os.ReadFile, ExpandOptions{KeepIncludesInCode: true})
			if err != nil {
				t.Fatal(err)
			}
			if got.Text != c.want {
				t.Errorf("da\n%q\nquería\n%q", got.Text, c.want)
			}
			if n := strings.Count(got.Text, "\n") + 1; len(got.Sources.Lines) != n {
				t.Errorf("%d orígenes para %d líneas", len(got.Sources.Lines), n)
			}
			// Una presentación no tiene comentarios así.
			deck, err := ExpandWithOptions(c.root, dir, os.ReadFile, ExpandOptions{KeepIncludesInCode: true, Presentation: true})
			if err != nil || strings.Contains(deck.Text, `\<`) || strings.Contains(deck.Text, `\>`) {
				t.Errorf("presentación: %q %v", deck.Text, err)
			}
		})
	}
}

func TestExpandWithOptions_CommentsAreLinear(t *testing.T) {
	dir := t.TempDir()
	const n = 100000
	for name, text := range map[string]string{
		"sin cerrar": strings.Repeat("<!-- a\n", n),
		"en prosa":   strings.Repeat("a <!-- b\n", n),
		"en línea":   strings.Repeat("<!-- ", n),
	} {
		if err := os.WriteFile(dir+"/x", []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := ExpandWithOptions("@include x\n-->", dir, os.ReadFile, ExpandOptions{KeepIncludesInCode: true}); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%s: %v", name, took)
		}
	}
}
