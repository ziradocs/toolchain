// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter_test

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/formatter"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

func documentTexts(doc *ast.AST) []string {
	var out []string
	for _, block := range doc.ContentBlocks {
		for _, el := range block.Elements {
			if e, ok := el.(*ast.TextElement); ok {
				out = append(out, e.Content)
			}
		}
	}
	return out
}

// Las definiciones de ligas por referencia van en su propio TextElement, una por
// línea, y fmt las escribe igual en los dos dialectos.
func TestFormatLinkReferences(t *testing.T) {
	source := "# T\n\nVer [a][1], ![b][im] y [c].\n\n[1]: https://a.mx \"T\"\n[im]: <a b.png>\nPegado.\n\n[//]: # (comentario)\n\nPrevio\n[c]: d\n\n[^1]: Nota.\n"
	want := []string{"Ver [a][1], ![b][im] y [c].", "[1]: https://a.mx \"T\"\n[im]: <a b.png>", "Pegado.", "[//]: # (comentario)", "Previo [c]: d", "[^1]: Nota."}
	for name, format := range map[string]func(*ast.AST) (string, error){"flex": formatter.FormatDocument, "strict": formatter.FormatDocumentStrict} {
		text := source
		for range 2 {
			doc, _ := parser.New(util.NewNoop()).ParseDocument(text, "x.doclang")
			if got := documentTexts(doc); strings.Join(got, "|") != strings.Join(want, "|") {
				t.Fatalf("%s: textos %q\nde\n%s", name, got, text)
			}
			out, err := format(doc)
			if err != nil {
				t.Fatal(err)
			}
			text = out
		}
	}

	// En una presentación son texto, como siempre.
	doc, _ := parser.New(util.NewNoop()).Parse("---\ntitle: T\n---\n\n# S\n\n[1]: a\n[2]: b\nc\n", "x.slidelang")
	if got := documentTexts(doc); strings.Join(got, "|") != "[1]: a [2]: b c" {
		t.Errorf("presentación: %q", got)
	}
}

// El comentario de un encabezado no llega a su id, y se queda en la fuente.
func TestFormatHeadingComment(t *testing.T) {
	source := "# T <!-- a -->\n\n## S <!-- b -->\n\nTexto.\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
	out, err := formatter.FormatDocument(doc)
	if err != nil || !strings.Contains(out, "# T <!-- a -->\n") || !strings.Contains(out, "## S <!-- b -->\n") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, el := range doc.ContentBlocks[0].Elements {
		if h, ok := el.(*ast.HeadingElement); ok && h.Anchor != "s" {
			t.Errorf("id %q", h.Anchor)
		}
	}
}
