// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"encoding/json"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// Un "***", "___" o "- - -" pegado a un párrafo es una raya (CommonMark): el
// normalizador lo cambiaba por "---", que hace título al párrafo.
func TestDocument_RuleBelowParagraphIsNotAHeading(t *testing.T) {
	for _, rule := range []string{"***", "___", "* * *", "_ _ _", "- - -", "- --", "*****", "  ***", "***  "} {
		for i, content := range []string{
			"# T\n\nuna\n" + rule + "\notra\n",
			"una\n" + rule + "\n" + rule + "\notra\n",
			"---\ntitle: x\n---\n\n# T\n\nuna\n" + rule + "\notra\n",
		} {
			if strings.Contains(rule, "-") && i > 0 {
				continue // "- - -" es una raya sólo donde el normalizador lo cambia; si no, una lista
			}
			doc, diags := New(util.NewNoop()).ParseDocument(content, "a.doclang")
			var texts []string
			for _, block := range doc.ContentBlocks {
				for _, element := range block.Elements {
					text, ok := element.(*ast.TextElement)
					if !ok || strings.Contains(text.Content, "<h") {
						t.Fatalf("%q: %#v", content, element)
					}
					texts = append(texts, text.Content)
				}
			}
			if got := strings.Join(texts, "|"); got != "una|otra" {
				t.Errorf("%q = %q", content, got)
			}
			for _, d := range diags {
				if strings.HasPrefix(d.Code, "FLEX") {
					t.Errorf("%q: %v", content, d)
				}
			}
		}
	}
}

// Los guiones que escribió el autor sí subrayan, aunque haya una raya arriba.
func TestDocument_DashesStillUnderlineBelowARule(t *testing.T) {
	doc, _ := New(util.NewNoop()).ParseDocument("# T\n\nuna\n***\ndos\n---\ntres\n----\n", "a.doclang")
	raw := documentJSON(t, doc)
	for _, want := range []string{"dos", "tres"} {
		if !strings.Contains(raw, `h2 id=\"`+want) {
			t.Errorf("sin título %q: %s", want, raw)
		}
	}
	if strings.Contains(raw, `h2 id=\"una`) {
		t.Errorf("la raya hizo título: %s", raw)
	}
}

// La marca del normalizador no llega a ningún texto: una cerca sin cerrar, un
// bloque y una lista se llevan la línea.
func TestDocument_RuleMarkIsNeverText(t *testing.T) {
	for _, content := range []string{"# T\n\n```\n***\n", "# T\n\n~~~\n***\n", ":::note\nuno\n***\ndos\n:::\n", "- a\n***\n", "> q\n***\n", "<<chart: bar>>\n***\n<<end>>\n", "$$\nx\n***\n", "| a |\n|---|\n***\n"} {
		doc, _ := New(util.NewNoop()).ParseDocument(content, "a.doclang")
		raw := documentJSON(t, doc)
		if strings.Contains(raw, `\f`) || strings.Contains(raw, `\u000c`) {
			t.Errorf("%q: %s", content, raw)
		}
	}
}

// documentJSON es el AST en JSON, sin escapar "<" y ">".
func documentJSON(t *testing.T, doc *ast.AST) string {
	t.Helper()
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
