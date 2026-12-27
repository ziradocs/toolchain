// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// Una línea o un documento muy largos se dibujan en un tiempo proporcional a su
// largo: con ocho veces más texto el tiempo no crece como su cuadrado (64).
func TestDocumentInlineLinearCost(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	for _, piece := range []string{
		"<!-- ", "<!-- a --> ", "a<br>", "[", "[a", "[a](", "[a](u) ", "[a]", "[a][r] ", "![a][r]", "[[r] ", "]", "`", "`` ` ",
		"https://a.mx/( ", "https://a.mx/x)", "https://a.mx", "www.", "www.a.", "<a", "<a@", "<https://a", "&amp;", "&", "\\", "\\[", "\\\n",
		"a\\\nb", "- a\\\n  b\\\n  ", "*a*[b*](u)", "**[a](u) ", "[a]{.x} ", "![a](u){w=1}", "{", "(", "https://a.mx/&a;", "a]: b\n", "[r]: u\n", "- a\n  ", "<!-- a -->\n", "_", "==", "$$", "$$ \\(", "\\(\\,", "$$a$$ "} {
		cost := func(n int) time.Duration {
			doc := ast.NewAST(pos)
			block := ast.NewContentBlock(pos, "content")
			block.Elements = []ast.Element{
				ast.NewTextElement(pos, "[r]: https://b.mx"),
				ast.NewTextElement(pos, strings.Repeat(piece, n/len(piece))),
			}
			doc.ContentBlocks = []ast.ContentBlock{*block}
			start := time.Now()
			GenerateDocumentHTML(doc, DocumentHTMLOptions{Footnotes: true}, &RenderContext{LiteralCode: true})
			return time.Since(start)
		}
		// Se repite sólo si parece lento: otra cosa pudo ocupar la máquina.
		var small, large time.Duration
		for try := 0; try < 4; try++ {
			small, large = cost(6_000), cost(48_000)
			if large < 24*small || large < 100*time.Millisecond {
				break
			}
			if try == 3 {
				t.Errorf("%q: %v con 6 KB y %v con 48 KB", piece, small, large)
			}
		}
	}
}
