// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

var positionsJSON = regexp.MustCompile(`"(?:position|endPosition)":\{[^}]*\},?`)

// Una cerca de mermaid vacía (```mermaid y ``` sin cuerpo, o <<mermaid>> y
// <<end>>) se escribe <<mermaid>> con su <<end>>. Antes fmt escribía solo
// <<mermaid>>, y la segunda lectura tomaba como cuerpo del diagrama el
// elemento hermano que seguía: un TEXT pasaba a ser el diagrama y el segundo
// fmt escribía otra cosa. En un documento, además, la cerca vacía llegaba
// hasta la siguiente línea con ``` (MermaidRule), tragándose el texto, los
// encabezados y las cercas de en medio.
func TestFormat_EmptyMermaidKeepsItsSiblings(t *testing.T) {
	type format func(*ast.AST) (string, error)
	slides := func(src string) (*ast.AST, error) {
		doc, _ := parser.New(util.NewNoop()).Parse(src, "")
		return doc, nil
	}
	docs := func(src string) (*ast.AST, error) {
		doc, _ := parser.New(util.NewNoop()).ParseDocument(src, "")
		return doc, nil
	}
	tests := []struct {
		name   string
		src    string
		parse  func(string) (*ast.AST, error)
		format format
		want   []string // tipos de los elementos de cada bloque, en orden
	}{
		{"deck flex, cerca", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n```mermaid\n```\n\ntexto\n", slides, FormatStrict, []string{"mermaid text"}},
		{"deck strict", "---\ntitle: T\nmode: strict\n---\n\nSLIDE content\n  title: \"Uno\"\n  <<mermaid>>\n  <<end>>\n  TEXT\n    texto\n", slides, FormatStrict, []string{"mermaid text"}},
		{"deck, con título y lista", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n<<mermaid title=\"T\">>\n<<end>>\n\n- a\n- b\n", slides, FormatStrict, []string{"mermaid points"}},
		{"deck, columna tipada", "---\ntitle: T\nmode: strict\n---\n\nSLIDE content\n  title: \"Uno\"\n  <<grid>>\n  <<column typed>>\n    <<mermaid>>\n    <<end>>\n    TEXT\n      t\n  <<column>>\n  c\n  <<end>>\n", slides, FormatStrict, []string{"grid"}},
		{"documento strict", "---\nmode: strict\n---\n\nSECTION \"Uno\"\n  <<mermaid>>\n  <<end>>\n  TEXT\n    texto\n", docs, FormatDocumentStrict, []string{"mermaid text"}},
		{"documento flex, otra cerca más abajo", "# Uno\n\n```mermaid\n```\n\ntexto\n\n## Dos\n\n```js\nx\n```\n", docs, FormatDocument, []string{"mermaid text text code"}},
		{"documento flex, cerca vacía de cuatro", "# Uno\n\n````mermaid\n````\n\ntexto\n\n```js\nx\n```\n", docs, FormatDocument, []string{"mermaid text code"}},
		{"documento flex, dos cercas vacías", "# Uno\n\n```mermaid\n```\n\n```mermaid\n```\n\n- a\n", docs, FormatDocument, []string{"mermaid mermaid points"}},
	}
	shape := func(doc *ast.AST) []string {
		var out []string
		for _, b := range doc.ContentBlocks {
			var types []string
			for _, e := range b.Elements {
				types = append(types, string(e.GetType()))
			}
			out = append(out, strings.Join(types, " "))
		}
		return out
	}
	astJSON := func(t *testing.T, doc *ast.AST) string {
		t.Helper()
		b, err := json.Marshal(doc.ContentBlocks)
		if err != nil {
			t.Fatal(err)
		}
		// Las posiciones cambian con el texto; el resto no puede cambiar.
		return positionsJSON.ReplaceAllString(string(b), "")
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := tt.parse(tt.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := shape(doc); strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("source parses as %q, want %q", got, tt.want)
			}
			out, err := tt.format(doc)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, "<<end>>") {
				t.Errorf("an empty mermaid is written without its <<end>>:\n%s", out)
			}
			again, err := tt.parse(out)
			if err != nil {
				t.Fatal(err)
			}
			if astJSON(t, again) != astJSON(t, doc) {
				t.Errorf("fmt changed the AST:\n%s", out)
			}
			second, err := tt.format(again)
			if err != nil {
				t.Fatal(err)
			}
			if second != out {
				t.Errorf("fmt is not idempotent:\n%s\n---\n%s", out, second)
			}
		})
	}
}
