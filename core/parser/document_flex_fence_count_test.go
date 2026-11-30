// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// TestParseDocument_HeadingAfterElementWithOddFenceLines: las líneas que
// consume un elemento son suyas. DocumentFlexParser contaba las que empiezan
// con ``` en todo lo que consumía un elemento, y una fórmula con una línea
// ``` adentro dejaba la cuenta en "dentro de una cerca": el "## Sec" de abajo
// se descartaba con un FLEX001 y el "### Sub" salía como texto (pq11.md). Con
// la cuenta quitada, la fórmula es opaca y los dos son encabezados, con y sin
// el normalizador, en CRLF también.
func TestParseDocument_HeadingAfterElementWithOddFenceLines(t *testing.T) {
	tail := "\n\n## Sec\n\nTexto de sec.\n\n### Sub\n\nMás.\n"
	cases := map[string]string{
		"dollar":       "# Doc\n\nIntro.\n\n$$\na = b\n```\nc = d\n$$" + tail,
		"dollar no h1": "Intro.\n\n$$\n```\n$$" + tail,
		"angle":        "# Doc\n\n<<math>>\na\n```\n<<end>>" + tail,
		"tilde":        "# Doc\n\n~~~math\na\n```\n~~~" + tail,
		"front matter": "---\ntitle: T\n---\n\n# Doc\n\n$$\na = b\n```\nc = d\n$$" + tail,
	}
	for name, src := range cases {
		for _, crlf := range []bool{false, true} {
			for _, normalize := range []bool{true, false} {
				in := src
				if crlf {
					in = strings.ReplaceAll(in, "\n", "\r\n")
				}
				p := New(util.NewNoop())
				p.SetNormalization(normalize)
				doc, diags := p.ParseDocument(in, "")
				for _, d := range diags {
					if d.RuleID == "FLEX001" {
						t.Errorf("%s (crlf=%v, normalize=%v): %s", name, crlf, normalize, d.Message)
					}
				}
				var headings []string
				for _, block := range doc.ContentBlocks {
					for _, el := range block.Elements {
						if text, ok := el.(*ast.TextElement); ok && text.Level > 0 {
							headings = append(headings, text.Content)
						}
						if text, ok := el.(*ast.TextElement); ok && strings.HasPrefix(text.Content, "### ") {
							t.Errorf("%s (crlf=%v, normalize=%v): %q is text, not a heading", name, crlf, normalize, text.Content)
						}
					}
				}
				if got := strings.Join(headings, " | "); got != `<h2 id="sec">Sec</h2> | <h3 id="sub">Sub</h3>` {
					t.Errorf("%s (crlf=%v, normalize=%v): headings %q", name, crlf, normalize, got)
				}
			}
		}
	}
}
