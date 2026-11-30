// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// Una presentación que empieza con un BOM UTF-8 antes del "---" (editores de
// Windows lo agregan) fallaba con "Missing FrontMatter delimiter", mientras
// que un documento con BOM compilaba. Ahora se lee como su versión sin BOM:
// mismo AST, mismas posiciones y mismos diagnósticos, en los tres modos.
func TestParse_BOMBeforeFrontMatterReadsLikeWithout(t *testing.T) {
	cases := map[string]string{
		"strict": "---\ntitle: \"T\"\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n  TEXT\n    hola\n  POINTS: uno\n",
		"flex":   "---\ntitle: \"T\"\nmode: flex\n---\n\n# A\n\nhola\n\n- uno\n- dos\n",
		"auto":   "---\ntitle: \"T\"\n---\n\n# A\n\nhola\n",
		// El error del frontmatter va en la línea 2, con o sin BOM.
		"frontmatter con error": "---\ntitle: [\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n",
	}
	for name, src := range cases {
		for _, eol := range []string{"\n", "\r\n"} {
			src := strings.ReplaceAll(src, "\n", eol)
			want, wantDiags := parser.New(util.NewNoop()).Parse(src, "s.slidelang")
			got, diags := parser.New(util.NewNoop()).Parse("\ufeff"+src, "s.slidelang")
			if name != "frontmatter con error" && (want == nil || len(want.ContentBlocks) == 0) {
				t.Fatalf("%s: the source without BOM should parse, got %+v %v", name, want, wantDiags)
			}
			if want == nil || got == nil {
				if got != want {
					t.Errorf("%s %q: with BOM got %+v, without %+v", name, eol, got, want)
				}
			} else if !reflect.DeepEqual(astJSON(t, got), astJSON(t, want)) {
				t.Errorf("%s %q: the AST with BOM differs from the one without", name, eol)
			}
			if !reflect.DeepEqual(diagKeys(diags), diagKeys(wantDiags)) {
				t.Errorf("%s %q: diagnostics with BOM differ:\n got %v\nwant %v", name, eol, diagKeys(diags), diagKeys(wantDiags))
			}
		}
	}
}

// Solo el BOM del principio del archivo se quita: uno en otro lugar es texto,
// y un BOM seguido de una línea en blanco antes del "---" sigue sin ser
// frontmatter (una presentación lo exige en la primera línea).
func TestParse_BOMOnlyAtTheStart(t *testing.T) {
	doc, diags := parser.New(util.NewNoop()).Parse("\ufeff---\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n  TEXT\n    a\ufeffb\n", "s.slidelang")
	if errs := errorMessagesOf(diags); len(errs) > 0 || doc == nil {
		t.Fatalf("want no errors, got %q", errs)
	}
	if text, ok := doc.ContentBlocks[0].Elements[0].(*ast.TextElement); !ok || text.Content != "a\ufeffb" {
		t.Errorf("want the inner U+FEFF kept, got %+v", doc.ContentBlocks[0].Elements[0])
	}
	if doc, _ := parser.New(util.NewNoop()).Parse("\ufeff\n---\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n", "s.slidelang"); doc != nil {
		t.Errorf("a blank line before the --- is still not frontmatter in a presentation, got %+v", doc)
	}
}

// Dos BOM seguidos (una herramienta que agrega el suyo a un archivo que ya lo
// traía) se quitan los dos: build los quitaba al expandir los @include y otra
// vez al parsear, y compilaba, mientras que fmt, el MCP y el WASM, que solo
// parsean, daban "Missing FrontMatter delimiter".
func TestParse_RunOfBOMsReadsLikeWithout(t *testing.T) {
	src := "---\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n  POINTS: uno\n"
	want, wantDiags := parser.New(util.NewNoop()).Parse(src, "s.slidelang")
	for _, bom := range []string{"\ufeff\ufeff", "\ufeff\ufeff\ufeff"} {
		got, diags := parser.New(util.NewNoop()).Parse(bom+src, "s.slidelang")
		if got == nil || !reflect.DeepEqual(astJSON(t, got), astJSON(t, want)) || !reflect.DeepEqual(diagKeys(diags), diagKeys(wantDiags)) {
			t.Errorf("%d BOMs: got %v %v, want the source without them", len([]rune(bom)), got, diagKeys(diags))
		}
		doc, _ := parser.New(util.NewNoop()).ParseDocument(bom+"---\ntitle: D\n---\n\n# A\n", "d.doclang")
		if doc == nil || doc.FrontMatter == nil || doc.FrontMatter.Title != "D" {
			t.Errorf("%d BOMs in a document: the frontmatter is not read", len([]rune(bom)))
		}
	}
}
