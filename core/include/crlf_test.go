// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package include

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// Un archivo incluido con CRLF en un raíz LF, o al revés, o los dos con CRLF,
// se expande al mismo texto que todo en LF: sin "\r" antes de ningún "\n", y
// con lo que el archivo incluido tiene dentro de un bloque de código igual
// que en LF. Hasta v2.62.0 cada línea de un archivo CRLF llegaba al texto
// expandido con su "\r", y de ahí al contenido del código.
func TestExpand_CRLFIncludesMatchLF(t *testing.T) {
	const part = "Texto de la parte.\n\n```go\nx := 1\n\ny := 2\n```\n\n```mermaid\ngraph TD\n  A --> B\n```\n"
	const strictPart = "  CODE go\n    x := 1\n\n    y := 2\n"
	toCRLF := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	for _, dialect := range []struct {
		name, root, part string
		file             string
		slides           bool
	}{
		{"documento flex", "---\ntitle: T\n---\n\n# A\n\n@include p.doclang\n\nFin.\n", part, "/base/p.doclang", false},
		{"documento strict", "---\nmode: strict\n---\n\nSECTION \"A\"\n@include p.doclang\n  TEXT\n    Fin.\n", strictPart, "/base/p.doclang", false},
		{"presentación flex", "---\ntitle: T\nmode: flex\n---\n\n# A\n\n@include p.slidelang\n", part, "/base/p.slidelang", true},
		{"presentación strict", "---\ntitle: T\nmode: strict\n---\n\nSLIDE s1\n@include p.slidelang\n", strictPart, "/base/p.slidelang", true},
	} {
		file := abs(t, dialect.file)
		lfText, lfSources, err := ExpandWithSourceMap(dialect.root, abs(t, "/base"), memFS(map[string]string{file: dialect.part}))
		if err != nil {
			t.Fatal(err)
		}
		parse := func(src string) *ast.AST {
			t.Helper()
			p := parser.New(util.NewNoop())
			var doc *ast.AST
			if dialect.slides {
				doc, _ = p.Parse(src, "s.slidelang")
			} else {
				doc, _ = p.ParseDocument(src, "d.doclang")
			}
			if doc == nil {
				t.Fatalf("%s: AST nil", dialect.name)
			}
			return doc
		}
		want := parse(lfText)
		for name, c := range map[string]struct{ root, part string }{
			"raíz LF, incluido CRLF": {dialect.root, toCRLF(dialect.part)},
			"raíz CRLF, incluido LF": {toCRLF(dialect.root), dialect.part},
			"los dos CRLF":           {toCRLF(dialect.root), toCRLF(dialect.part)},
		} {
			t.Run(dialect.name+"/"+name, func(t *testing.T) {
				files := map[string]string{file: c.part}
				text, sources, err := ExpandWithSourceMap(c.root, abs(t, "/base"), memFS(files))
				if err != nil {
					t.Fatal(err)
				}
				if text != lfText {
					t.Errorf("texto expandido:\n got %q\nwant %q", text, lfText)
				}
				if !reflect.DeepEqual(sources, lfSources) {
					t.Errorf("SourceMap %v, want %v", sources, lfSources)
				}
				res, err := ExpandWithOptions(c.root, abs(t, "/base"), memFS(files), ExpandOptions{KeepIncludesInCode: true, Presentation: dialect.slides})
				if err != nil {
					t.Fatal(err)
				}
				lfRes, err := ExpandWithOptions(dialect.root, abs(t, "/base"), memFS(map[string]string{file: dialect.part}), ExpandOptions{KeepIncludesInCode: true, Presentation: dialect.slides})
				if err != nil {
					t.Fatal(err)
				}
				if res.Text != lfRes.Text || !reflect.DeepEqual(res.Sources, lfRes.Sources) {
					t.Errorf("con KeepIncludesInCode:\n got %q\nwant %q", res.Text, lfRes.Text)
				}
				if got := parse(text); !reflect.DeepEqual(got, want) {
					t.Errorf("el AST de lo expandido difiere del de LF")
				}
			})
		}
	}
}

// Un archivo incluido que empieza con un BOM UTF-8 dejaba su primera línea
// con el BOM adelante: en un documento, "# Inc" salía como párrafo; en una
// presentación, "SLIDE content" era "unexpected content". Ahora se expande
// como su versión sin BOM, con o sin frontmatter, y también el raíz.
func TestExpand_IncludedFileWithBOMExpandsLikeWithout(t *testing.T) {
	for name, tc := range map[string]struct{ root, frag string }{
		"documento":              {"---\ntitle: D\n---\n\n# A\n\n@include frag.doclang\n", "# Inc\n\ntexto\n"},
		"documento, frontmatter": {"# A\n\n@include frag.doclang\n", "---\ntitle: F\n---\n# Inc\n"},
		"presentación":           {"---\nmode: strict\n---\n\nSLIDE content\n  title: \"A\"\n\n@include frag.doclang\n", "SLIDE content\n  title: \"Inc\"\n"},
		"raíz sin frontmatter":   {"@include frag.doclang\n", "# Inc\n"},
		"CRLF en el archivo":     {"# A\n\n@include frag.doclang\n", "# Inc\r\n\r\ntexto\r\n"},
	} {
		for _, rootBOM := range []string{"", "\ufeff"} {
			want, wantSources, err := ExpandWithSourceMap(tc.root, "/base", memFS(map[string]string{"/base/frag.doclang": tc.frag}))
			if err != nil {
				t.Fatal(err)
			}
			got, sources, err := ExpandWithSourceMap(rootBOM+tc.root, "/base", memFS(map[string]string{"/base/frag.doclang": "\ufeff" + tc.frag}))
			if err != nil {
				t.Fatal(err)
			}
			if got != want || strings.Contains(got, "\ufeff") {
				t.Errorf("%s (BOM en el raíz %v): got %q, want %q", name, rootBOM != "", got, want)
			}
			if !reflect.DeepEqual(sources, wantSources) {
				t.Errorf("%s: the source map differs:\n got %+v\nwant %+v", name, sources, wantSources)
			}
		}
	}
}
