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

func quoteDocument(content string) string {
	pos := diagnostics.NewPosition(1, 1)
	doc := ast.NewAST(pos)
	block := ast.NewContentBlock(pos, "title")
	block.Elements = append(block.Elements, ast.NewQuoteElement(pos, content))
	doc.ContentBlocks = append(doc.ContentBlocks, *block)
	html := GenerateDocumentHTML(doc, DocumentHTMLOptions{}, nil)
	start, end := strings.Index(html, "<blockquote>"), strings.LastIndex(html, "</blockquote>")
	return html[start : end+len("</blockquote>")]
}

func TestQuoteParagraphsInDocuments(t *testing.T) {
	for _, c := range []struct{ content, want string }{
		{"uno", "<p>uno</p>"},
		{"uno\ndos", "<p>uno<br>dos</p>"},
		{"uno\n\ndos", "<p>uno</p><p>dos</p>"},
		{"uno\n\n- a\n\n- b\n\ndos\n\n\ntres", "<p>uno</p><ul><li>a</li><li>b</li></ul><p>dos</p><p>tres</p>"},
		{"uno\n> dos\n>\n> > tres\n\ncuatro", "<p>uno</p><blockquote><p>dos</p><blockquote><p>tres</p></blockquote></blockquote><p>cuatro</p>"},
		{"> uno\ndos", "<blockquote><p>uno<br>dos</p></blockquote>"},
		{"uno\n>\n\ndos", "<p>uno</p><p>dos</p>"},
		{"uno > dos <b>", "<p>uno &gt; dos &lt;b&gt;</p>"},
	} {
		if got := quoteDocument(c.content); got != "<blockquote>"+c.want+"</blockquote>" {
			t.Errorf("%q:\n%s\nquiero:\n%s", c.content, got, c.want)
		}
	}
	// Una presentación no cambia.
	quote := ast.NewQuoteElement(diagnostics.NewPosition(1, 1), "uno\n\n> dos")
	if got := RenderElementToHTML(quote, map[string]interface{}{}, nil); strings.Count(got, "<p>") != 1 || !strings.Contains(got, "&gt; dos") {
		t.Errorf("presentación: %s", got)
	}
}

// Una línea con miles de ">" no anida miles de citas ni se copia entera en cada
// nivel.
func TestQuoteParagraphsDepth(t *testing.T) {
	start := time.Now()
	html := quoteDocument(strings.Repeat(">", 20_000) + " a")
	if n := strings.Count(html, "<blockquote>"); n != maxQuoteDepth+1 {
		t.Errorf("%d citas", n)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("tarda %v", d)
	}
}

// Miles de párrafos y de citas anidadas cuestan en proporción al largo.
func TestQuoteParagraphsLinear(t *testing.T) {
	cost := func(n int) time.Duration {
		content := strings.Repeat("a {{b}}\n\n> c\nd\n\n- e\n\n", n) + "f"
		best := time.Hour
		for range 3 {
			start := time.Now()
			renderQuoteProse(content, withQuoteParagraphs(map[string]interface{}{"b": "x"}), 0)
			best = min(best, time.Since(start))
		}
		return best
	}
	small, large := cost(500), cost(4000)
	t.Logf("500: %v, 4000: %v", small, large)
	if large > time.Second && large > 24*small {
		t.Errorf("500 → %v, 4000 → %v", small, large)
	}
}
