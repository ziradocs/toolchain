// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package transform

import (
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// hard-breaks-v1 dice que el <br> de un párrafo es un salto: quitarla con <br>
// presentes lo dejaría escrito en la lámina. Sin ninguno ya no protege nada.
func TestHardBreaksCannotBeLost(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	build := func(content string, declared bool) *ast.AST {
		doc := ast.NewAST(pos)
		doc.ContentBlocks = []ast.ContentBlock{*ast.NewContentBlock(pos, "content")}
		doc.ContentBlocks[0].Elements = []ast.Element{ast.NewTextElement(pos, content)}
		if declared {
			doc.Capabilities = []string{ast.HardBreaksCapability}
			doc.SchemaVersion = ast.HardBreaksSchemaVersion
		}
		return doc
	}
	for _, tc := range []struct {
		name          string
		before, after *ast.AST
		lost          bool
	}{
		{"quitada con <br>", build("a<br>b", true), build("a<br>b", false), true},
		{"quitada sin <br>", build("a<br>b", true), build("a b", false), false},
		{"conservada", build("a<br>b", true), build("c<br>d", true), false},
		{"nunca declarada", build("a<br>b", false), build("a<br>b", false), false},
	} {
		if got := hardBreaksLost(tc.before, tc.after); got != tc.lost {
			t.Errorf("%s: hardBreaksLost = %v", tc.name, got)
		}
		_, err := RunBuiltins(tc.before, []Transform{func(*ast.AST) (*ast.AST, error) { return tc.after, nil }})
		if lost := err != nil && strings.Contains(err.Error(), ast.HardBreaksCapability); lost != tc.lost {
			t.Errorf("%s: RunBuiltins = %v", tc.name, err)
		}
	}
}

// hardBreaksDeck es un deck con la capability en la fuente y content en su único
// párrafo, con el contrato que le pone el parser.
func hardBreaksDeck(content string) *ast.AST {
	pos := diagnostics.NewPosition(1, 1)
	doc := ast.NewAST(pos)
	doc.FrontMatter = ast.NewFrontMatterNode(pos)
	doc.FrontMatter.ASTCapabilities = []string{ast.HardBreaksCapability}
	doc.ContentBlocks = []ast.ContentBlock{*ast.NewContentBlock(pos, "content")}
	doc.ContentBlocks[0].Elements = []ast.Element{ast.NewTextElement(pos, content)}
	ast.SetTableContract(doc)
	return doc
}

// El <br> del destino de un enlace es texto, hasta que un \ref en su etiqueta
// se vuelve otro enlace y el de afuera deja de serlo.
func TestRunBuiltinsDeclaresHardBreaksThatAppear(t *testing.T) {
	doc := hardBreaksDeck(`[ver \ref{fig:a}](u<br>v)`)
	if doc.SchemaVersion != ast.LegacySchemaVersion || len(doc.Capabilities) != 0 {
		t.Fatalf("fixture: %s %v", doc.SchemaVersion, doc.Capabilities)
	}
	out, err := RunBuiltins(doc, []Transform{func(d *ast.AST) (*ast.AST, error) {
		text := d.ContentBlocks[0].Elements[0].(*ast.TextElement)
		text.Content = strings.ReplaceAll(text.Content, `\ref{fig:a}`, "[Figura 1](#fig-a)")
		return d, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out.SchemaVersion != ast.HardBreaksSchemaVersion || len(out.Capabilities) != 1 || out.Capabilities[0] != ast.HardBreaksCapability {
		t.Errorf("contrato = %s %v", out.SchemaVersion, out.Capabilities)
	}
}

// Un filtro real que quita la capability y deja el <br> se rechaza; si quita
// también el <br>, o no toca nada, pasa.
func TestRunFiltersProtectHardBreaks(t *testing.T) {
	handshake := `if [ "$1" = "--ziradocs-capabilities" ]; then
echo '{"astSchemaVersions":["` + ast.HardBreaksSchemaVersion + `"],"features":["` + ast.HardBreaksCapability + `"]}'
exit 0
fi
`
	drop := `s/"schemaVersion":"` + ast.HardBreaksSchemaVersion + `"/"schemaVersion":"` + ast.LegacySchemaVersion + `"/; s/"capabilities":\["` + ast.HardBreaksCapability + `"\],*//`
	for _, tc := range []struct {
		name, script string
		lost         bool
	}{
		{"identidad", "cat", false},
		{"quita la capability", "sed '" + drop + "'", true},
		{"quita la capability y el <br>", "sed '" + drop + `; s/a\\u003cbr\\u003eb/a b/; s/a<br>b/a b/'`, false},
	} {
		// La capability queda solo en la raíz, como en un AST que llega en JSON.
		doc := hardBreaksDeck("a<br>b")
		doc.FrontMatter = nil
		_, err := RunFilters(doc, []string{writeFilter(t, handshake+tc.script)}, 5*time.Second)
		if lost := err != nil && strings.Contains(err.Error(), "hard-breaks-v1 was removed while"); lost != tc.lost || (!tc.lost && err != nil) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
