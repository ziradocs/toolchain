// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"errors"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

func parseSlides(t *testing.T, src string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).Parse(src, "t.slidelang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("does not parse: %s\n%s", d.String(), src)
		}
	}
	return doc
}

// transpile runs the same two steps as `slidelang fmt` and returns the strict
// text together with the AST it re-parses to.
func transpile(t *testing.T, src string) (string, *ast.AST) {
	t.Helper()
	out, err := FormatStrict(parseSlides(t, src))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	return out, parseSlides(t, out)
}

func codeContents(doc *ast.AST) []string {
	var out []string
	_ = ast.Walk(doc, func(n ast.Node) error {
		if c, ok := n.(*ast.CodeElement); ok {
			out = append(out, c.Content)
		}
		return nil
	})
	return out
}

// A fenced block that ends a slide, ends the deck, or sits between other
// elements must come back with exactly the content it had. The strict parser
// reads blank lines after CODE as part of its body, so the blank line that
// used to separate one SLIDE from the next added a "\n" to the code.
func TestFlexToStrict_CodeContentKeepsItsTrailingNewlines(t *testing.T) {
	cases := map[string]string{
		"last element of a slide":  "---\nmode: flex\n---\n\n## One\n\n```go\nx := 1\n```\n\n---\n\n## Two\n\nbody\n",
		"last element of the deck": "---\nmode: flex\n---\n\n## One\n\ntext\n\n---\n\n## Two\n\n```go\nx := 1\n```\n",
		"between elements":         "---\nmode: flex\n---\n\n## One\n\n```go\nx := 1\n```\n\nafter\n\n---\n\n## Two\n\nbody\n",
		"blank line inside":        "---\nmode: flex\n---\n\n## One\n\n```go\nx := 1\n\ny := 2\n```\n\n---\n\n## Two\n\nbody\n",
		"trailing blank line":      "---\nmode: flex\n---\n\n## One\n\n```go\nx := 1\n\n```\n\n---\n\n## Two\n\nbody\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			want := codeContents(parseSlides(t, src))
			out, reparsed := transpile(t, src)
			got := codeContents(reparsed)
			if len(want) != len(got) {
				t.Fatalf("code blocks: %d before, %d after\n%s", len(want), len(got), out)
			}
			for i := range want {
				if want[i] != got[i] {
					t.Errorf("code block %d: %q before, %q after\n%s", i, want[i], got[i], out)
				}
			}
			again, err := FormatStrict(reparsed)
			if err != nil {
				t.Fatalf("second FormatStrict: %v", err)
			}
			if again != out {
				t.Errorf("not idempotent:\n--- first ---\n%s\n--- second ---\n%s", out, again)
			}
		})
	}
}

// A last slide with no title and no declared layout is "closing" once the
// linter has run. The formatter has to say so: a literal `SLIDE content` would
// declare the layout and the rule would no longer reclassify it.
func TestFormatStrict_WritesTheInferredClosingLayout(t *testing.T) {
	src := "---\nmode: flex\n---\n\n# Deck\n\n---\n\n## Middle\n\n- a\n\n---\n\nThanks\n"
	out, _ := transpile(t, src)
	if !strings.Contains(out, "SLIDE closing\n") {
		t.Fatalf("the last slide should be written as closing:\n%s", out)
	}
	if strings.Count(out, "SLIDE closing") != 1 {
		t.Errorf("only the last slide is inferred as closing:\n%s", out)
	}
}

func TestFormatStrict_KeepsADeclaredContentLayoutOnTheLastSlide(t *testing.T) {
	src := "---\nmode: strict\n---\n\nSLIDE title\n  heading: \"Deck\"\n\nSLIDE content\n  TEXT\n    Thanks\n"
	out, err := FormatStrict(parseSlides(t, src))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if strings.Contains(out, "SLIDE closing") {
		t.Errorf("a declared layout must not be rewritten:\n%s", out)
	}
}

func TestContentBlock_InfersClosingLayout(t *testing.T) {
	tests := []struct {
		name  string
		block ast.ContentBlock
		want  bool
	}{
		{"untitled content", ast.ContentBlock{BlockType: "content"}, true},
		{"no type", ast.ContentBlock{}, true},
		{"default type", ast.ContentBlock{BlockType: "default"}, true},
		{"declared layout", ast.ContentBlock{BlockType: "content", LayoutDeclared: true}, false},
		{"has a title", ast.ContentBlock{BlockType: "content", Title: "T"}, false},
		{"has a heading", ast.ContentBlock{BlockType: "content", Heading: "H"}, false},
		{"other layout", ast.ContentBlock{BlockType: "section"}, false},
	}
	for _, tt := range tests {
		if got := tt.block.InfersClosingLayout(); got != tt.want {
			t.Errorf("%s: InfersClosingLayout() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A subsection heading keeps the emphasis the author wrote.
func TestFlexToStrict_HeadingKeepsInlineEmphasis(t *testing.T) {
	src := "---\nmode: flex\n---\n\n## One\n\n#### 1. **Bold** and *soft* and `code`\n\ntext\n"
	out, _ := transpile(t, src)
	if !strings.Contains(out, "SECTION \"1. **Bold** and *soft* and `code`\"") {
		t.Errorf("the heading lost its emphasis:\n%s", out)
	}
}

func TestAsDocumentHeading_WithoutSource(t *testing.T) {
	h := ast.NewRawHTMLTextElement(diagnostics.NewPosition(3, 1), `<h2 id="the-important-part">The <strong>important</strong> part</h2>`)
	h.Level = 2
	got, ok := asDocumentHeading(h)
	if !ok {
		t.Fatal("not recognised as a heading")
	}
	if got.text != "The important part" || got.level != 2 || got.id != "the-important-part" {
		t.Errorf("asDocumentHeading = %+v", got)
	}
}

// The source is only trusted while Content is still the HTML it produced.
func TestAsDocumentHeading_StaleSourceIsIgnored(t *testing.T) {
	h := ast.NewRawHTMLTextElement(diagnostics.NewPosition(3, 1), `<h2 id="x">Edited elsewhere</h2>`)
	h.Level = 2
	h.HeadingSource = "Original"
	h.HeadingAnchor = "x"
	h.HeadingContent = `<h2 id="x">Original</h2>`
	got, ok := asDocumentHeading(h)
	if !ok || got.text != "Edited elsewhere" {
		t.Errorf("asDocumentHeading = %+v, %v", got, ok)
	}
}

// A combo chart written with the nested YAML form carries one empty axis per
// series. Writing nothing back would re-parse as nil, a different AST.
func TestFormatChart_AllEmptySeriesAxesAreWritten(t *testing.T) {
	chart := ast.NewChartElement(diagnostics.NewPosition(3, 1), "combo")
	chart.SeriesTypes = []string{"bar", "line"}
	chart.Series = []string{"A", "B"}
	chart.SeriesAxes = []string{"", ""}
	chart.Data = [][]interface{}{{"Q1", 1.0, 2.0}}
	out, err := FormatStrict(chartDoc(chart))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if !strings.Contains(out, `yAxisID: ["", ""]`) {
		t.Fatalf("yAxisID missing:\n%s", out)
	}
	reparsed := parseSlides(t, out)
	var got []string
	_ = ast.Walk(reparsed, func(n ast.Node) error {
		if c, ok := n.(*ast.ChartElement); ok {
			got = c.SeriesAxes
		}
		return nil
	})
	if len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Errorf("SeriesAxes after round-trip = %#v", got)
	}
}

func imageContexts(doc *ast.AST) []ast.ImageContext {
	var out []ast.ImageContext
	for _, img := range collectImages(doc) {
		out = append(out, img.Context)
	}
	return out
}

// An image's context is inferred from the text around it, and flex and strict
// read that text differently. fmt has to carry the value the flex source had.
func TestFlexToStrict_ImageContextSurvives(t *testing.T) {
	cases := map[string]string{
		"cover":      "---\nmode: flex\n---\n\n# Deck\n\n## Sub\n\n![Logo](logo.png)\n\n---\n\n## Two\n\ntext\n",
		"standalone": "---\nmode: flex\n---\n\n# Deck\n\n---\n\n## Two\n\ntext\n\n- a\n- b\n- c\n\n![Photo](photo.png)\n",
		"gallery":    "---\nmode: flex\n---\n\n# Deck\n\n---\n\n## Two\n\n![A](a.png)\n![B](b.png)\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			want := imageContexts(parseSlides(t, src))
			out, reparsed := transpile(t, src)
			got := imageContexts(reparsed)
			if len(want) == 0 || len(want) != len(got) {
				t.Fatalf("images: %v before, %v after\n%s", want, got, out)
			}
			for i := range want {
				if want[i] != got[i] {
					t.Errorf("image %d: context %q before, %q after\n%s", i, want[i], got[i], out)
				}
			}
			again, err := FormatStrict(reparsed)
			if err != nil {
				t.Fatalf("second FormatStrict: %v", err)
			}
			if again != out {
				t.Errorf("not idempotent:\n--- first ---\n%s\n--- second ---\n%s", out, again)
			}
		})
	}
}

// A strict source whose images already infer the context they had gets no
// `context:` line: formatting it does not add noise.
func TestFormatStrict_ImageContextOnlyWhenNeeded(t *testing.T) {
	src := "---\nmode: strict\n---\n\nSLIDE content\n  title: \"One\"\n  TEXT\n    a\n  TEXT\n    b\n  TEXT\n    c\n  IMAGE \"a.png\" \"alt\"\n\nSLIDE content\n  title: \"Two\"\n  TEXT\n    x\n"
	out, err := FormatStrict(parseSlides(t, src))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if strings.Contains(out, "context:") {
		t.Errorf("an inferable context must not be written:\n%s", out)
	}
	if out != src {
		t.Errorf("canonical strict text changed:\n--- want ---\n%s\n--- got ---\n%s", src, out)
	}
}

// The window that makes two images a gallery is a count of lines, so the
// `context:` line written for one image can change what the other infers. The
// pass has to read its own output back until nothing differs.
func TestFlexToStrict_ImageContextsSettle(t *testing.T) {
	cases := map[string]string{
		// Two images a few lines apart where only the first is a cover.
		"cover and a nearby image": "---\nmode: flex\n---\n\n# Deck\n\n![Cover](cover.png)\n\ntext\n\n![Other](other.png)\n\n---\n\n## Two\n\nbody\n",
		// Several images in a row, some of them galleries in flex.
		"a row of images": "---\nmode: flex\n---\n\n# Deck\n\n---\n\n## Two\n\n![A](a.png)\n![B](b.png)\n![C](c.png)\n\ntext\n\n![D](d.png)\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			want := imageContexts(parseSlides(t, src))
			out, reparsed := transpile(t, src)
			got := imageContexts(reparsed)
			if len(want) != len(got) {
				t.Fatalf("images: %v before, %v after\n%s", want, got, out)
			}
			for i := range want {
				if want[i] != got[i] {
					t.Errorf("image %d: context %q before, %q after\n%s", i, want[i], got[i], out)
				}
			}
		})
	}
}

// Node identities are written as comments after the contexts are placed. The
// parser removes those lines before it infers anything, so they must not move a
// context.
func TestFormatStrict_NodeIDsDoNotMoveImageContexts(t *testing.T) {
	src := "---\nmode: strict\n---\n\nSLIDE content\n  title: \"T\"\n  IMAGE \"a.png\" \"a\"\n  TEXT\n    x\n  TEXT\n    y\n  IMAGE \"b.png\" \"b\"\n"
	doc := parseSlides(t, src)
	imgs := collectImages(doc)
	if len(imgs) != 2 || imgs[0].Context != ast.ImageContextGallery {
		t.Fatalf("fixture should read as a gallery, got %v", imageContexts(doc))
	}
	imgs[1].NodeID = "Second"
	doc.ContentBlocks[0].NodeID = "Slide"
	out, err := FormatStrict(doc)
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if !strings.Contains(out, "<!-- node-id: Second -->") {
		t.Fatalf("the node identity was not written:\n%s", out)
	}
	got := imageContexts(parseSlides(t, out))
	if len(got) != 2 || got[0] != imgs[0].Context || got[1] != imgs[1].Context {
		t.Errorf("contexts %v after, %v before\n%s", got, imageContexts(doc), out)
	}
}

// Images at every distance from each other, with and without a cover, so the
// gallery window and the other heuristics are crossed at their edges.
func TestFlexToStrict_ImageContextsAtEveryDistance(t *testing.T) {
	for _, cover := range []bool{false, true} {
		for gap := 0; gap <= 8; gap++ {
			var b strings.Builder
			b.WriteString("---\nmode: flex\n---\n\n# Deck\n\n")
			if cover {
				b.WriteString("![Cover](cover.png)\n\n")
			}
			b.WriteString("---\n\n## Two\n\n![A](a.png)\n")
			for i := 0; i < gap; i++ {
				b.WriteString("\npara " + string(rune('a'+i)) + "\n")
			}
			b.WriteString("\n![B](b.png)\n\ntail\n")
			src := b.String()
			t.Run(strings.ReplaceAll(strings.TrimSpace(strings.Join([]string{map[bool]string{true: "cover", false: "plain"}[cover], string(rune('0' + gap))}, "-")), " ", "_"), func(t *testing.T) {
				want := imageContexts(parseSlides(t, src))
				out, reparsed := transpile(t, src)
				got := imageContexts(reparsed)
				if len(want) != len(got) {
					t.Fatalf("images: %v before, %v after\n%s", want, got, out)
				}
				for i := range want {
					if want[i] != got[i] {
						t.Errorf("image %d: context %q before, %q after\n%s", i, want[i], got[i], out)
					}
				}
			})
		}
	}
}

// An image inside a ::: block is raw text for strict, so it is not an image when
// the formatted text is read back and its context cannot be kept. That has to be
// an error naming the element, not a silent loss of the cover's context.
func TestFlexToStrict_ImageInsideABlockIsReported(t *testing.T) {
	cases := map[string]string{
		"cover and a card image": "---\nmode: flex\n---\n\n# Deck\n\n## Sub\n\n![Logo](logo.png)\n\n---\n\n## Two\n\n:::card\n![In](in.png)\n:::\n\n![Z](z.png)\n",
		"only a columns image":   "---\nmode: flex\n---\n\n## One\n\n:::columns\n![In](in.png)\n:::\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := FormatStrict(parseSlides(t, src))
			var uerr *UnsupportedElementError
			if !errors.As(err, &uerr) {
				t.Fatalf("want an UnsupportedElementError, got %v", err)
			}
			// The block check runs first and names the block; the image check
			// is the net under it for an image that strict reads as raw text
			// outside a block's elements.
			if uerr.NodeType != "special_block" && uerr.NodeType != "image" {
				t.Errorf("NodeType = %q, want special_block or image", uerr.NodeType)
			}
		})
	}
}

func elementShape(doc *ast.AST) []string {
	var out []string
	for _, b := range doc.ContentBlocks {
		out = append(out, "slide")
		for _, el := range b.Elements {
			s := string(el.GetType())
			if d, ok := el.(*ast.DirectiveNode); ok && d.Name == "notes" {
				s += "=" + d.Parameters["content"].(string)
			}
			out = append(out, s)
		}
	}
	return out
}

// The multi-line body of @notes runs until a blank line, so an element written
// right behind it was read as more notes: the slide lost elements and the notes
// grew. The formatter now closes the body with a blank line and writes empty
// notes as @notes "".
func TestFlexToStrict_NotesDoNotSwallowTheNextElements(t *testing.T) {
	cases := map[string]string{
		"single line then heading and quote": "---\nmode: flex\n---\n\n## One\n\ntext\n\n@notes \"Say this first.\"\n\n### Sub\n\n> a quote\n\n---\n\n## Two\n\nbody\n",
		"multi-line block then text":         "---\nmode: flex\n---\n\n## One\n\n@notes:\nfirst line\nsecond line\n\nafter the notes\n\n---\n\n## Two\n\nbody\n",
		"notes last in the slide":            "---\nmode: flex\n---\n\n## One\n\ntext\n\n@notes \"Last.\"\n\n---\n\n## Two\n\nbody\n",
		"empty notes then text":              "---\nmode: flex\n---\n\n## One\n\n@notes \"\"\n\ntext after\n\n---\n\n## Two\n\nbody\n",
		"notes that start with a hash":       "---\nmode: flex\n---\n\n## One\n\n@notes \"# not a heading\"\n\ntext after\n\n---\n\n## Two\n\nbody\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			want := elementShape(parseSlides(t, src))
			out, reparsed := transpile(t, src)
			got := elementShape(reparsed)
			if strings.Join(want, "|") != strings.Join(got, "|") {
				t.Errorf("shape changed\n before: %q\n after:  %q\n%s", want, got, out)
			}
			again, err := FormatStrict(reparsed)
			if err != nil {
				t.Fatalf("second FormatStrict: %v", err)
			}
			if again != out {
				t.Errorf("not idempotent:\n--- first ---\n%s\n--- second ---\n%s", out, again)
			}
		})
	}
}

func TestFormatNotes(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		want      string
		multiline bool
		wantErr   bool
	}{
		{"empty", "", `@notes ""`, false, false},
		{"one line", "Say this.", "@notes\n  Say this.", true, false},
		{"two lines", "a\nb", "@notes\n  a\n  b", true, false},
		{"hash start, one line", "# Heading", `@notes "# Heading"`, false, false},
		{"hash start, two lines", "a\n# b", "", false, true},
		{"empty line inside", "a\n\nb", "", false, true},
		{"padded line", " a", `@notes " a"`, false, false},
		{"quotes at both ends", `"One" and "two"`, "@notes\n  \"One\" and \"two\"", true, false},
		{"padded line that ends with a quote", ` say "hi"`, `@notes " say "hi""`, false, false},
	}
	for _, tt := range tests {
		got, multiline, err := formatNotes(tt.content)
		if (err != nil) != tt.wantErr || got != tt.want || multiline != tt.multiline {
			t.Errorf("%s: formatNotes(%q) = %q, %v, %v; want %q, %v, wantErr=%v", tt.name, tt.content, got, multiline, err, tt.want, tt.multiline, tt.wantErr)
		}
	}
}

// unreadableBlock builds a block that strict has no text for: the nested code
// element holds two lines while the block content has one line between the fence
// markers, which cannot happen to a parsed block (the two views come from the same
// lines) but can in a tree built or edited by hand. The tabs block wraps the card
// that holds the code.
func unreadableBlock() *ast.AST {
	pos := diagnostics.NewPosition(5, 1)
	code := ast.NewCodeElement(pos, "go", "a\nb")
	inner := ast.NewSpecialBlockElement(pos, "card", "```go\nx\n```")
	inner.Title = "Inner"
	inner.Elements = []ast.Element{code}
	outer := ast.NewSpecialBlockElement(pos, "tabs", ":::card Inner\n```go\nx\n```\n:::")
	outer.Title = "Outer"
	outer.Elements = []ast.Element{inner}
	return chartDoc(outer)
}

// A block whose nested elements strict cannot give back is refused by name,
// and the error names the innermost block.
func TestFlexToStrict_NestedBlockElementsAreRefused(t *testing.T) {
	_, err := FormatStrict(unreadableBlock())
	var uerr *UnsupportedElementError
	if !errors.As(err, &uerr) || uerr.NodeType != "special_block" {
		t.Fatalf("want an UnsupportedElementError for special_block, got %v", err)
	}
	if !strings.Contains(uerr.Reason, ":::card Inner") {
		t.Errorf("the reason should name the innermost block: %s", uerr.Reason)
	}
}

// A block with only prose is not affected: Content is all there is to keep.
func TestFlexToStrict_PlainSpecialBlockStillTranspiles(t *testing.T) {
	src := "---\nmode: flex\n---\n\n## One\n\n:::info Heads up\nJust prose here.\n:::\n"
	out, _ := transpile(t, src)
	if !strings.Contains(out, ":::info Heads up") {
		t.Errorf("the block was not written:\n%s", out)
	}
}

func TestFlexToStrict_NestedBlocksInDocumentsAreRefused(t *testing.T) {
	src := "---\nmode: flex\n---\n\n# Doc\n\n:::card T\n### H\nbody\n:::\n"
	p := parser.New(util.NewNoop())
	doc, diags := p.ParseDocument(src, "d.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("does not parse: %s", d.String())
		}
	}
	_, err := FormatDocumentStrict(doc)
	var uerr *UnsupportedElementError
	if !errors.As(err, &uerr) || uerr.NodeType != "special_block" {
		t.Fatalf("want an UnsupportedElementError for special_block, got %v", err)
	}
}

func TestCheckNestedBlockElements_FailsClosedWhenTheTextDoesNotReadBack(t *testing.T) {
	doc := parseSlides(t, "---\nmode: flex\n---\n\n## One\n\n:::card\n### H\nbody\n:::\n")
	err := checkNestedBlockElements(doc, nil)
	var uerr *UnsupportedElementError
	if !errors.As(err, &uerr) {
		t.Fatalf("want an UnsupportedElementError, got %v", err)
	}
	// Different number of blocks: an empty slide read back.
	empty := parseSlides(t, "---\nmode: strict\n---\n\nSLIDE content\n  title: \"x\"\n")
	if err := checkNestedBlockElements(doc, empty); err == nil {
		t.Error("a block that did not come back must be reported")
	}
}

func TestFlexToStrict_NestedBlockErrorNamesTheColumn(t *testing.T) {
	src := "---\nmode: flex\n---\n\n## One\n\n:::: grid\n::: column\n### H\ntext\n:::\n::: column\nother\n:::\n::::\n"
	_, err := FormatStrict(parseSlides(t, src))
	var uerr *UnsupportedElementError
	if !errors.As(err, &uerr) {
		t.Fatalf("want an UnsupportedElementError, got %v", err)
	}
	if !strings.Contains(uerr.Reason, "column") {
		t.Errorf("the reason should name the column that loses its heading, got: %s", uerr.Reason)
	}
}

func quoteContents(doc *ast.AST) []string {
	var out []string
	for _, el := range allElements(doc) {
		if q, ok := el.(*ast.QuoteElement); ok {
			out = append(out, q.Content+"|"+q.Author+"|"+q.Source)
		}
	}
	return out
}

func allElements(doc *ast.AST) []ast.Element {
	var out []ast.Element
	_ = ast.Walk(doc, func(n ast.Node) error {
		if el, ok := n.(ast.Element); ok {
			out = append(out, el)
		}
		return nil
	})
	return out
}

// A flex quote with an empty ">" line has an empty line in its content. Strict
// writes it as an empty line inside an indented body.
func TestFlexToStrict_QuoteWithEmptyLine(t *testing.T) {
	cases := map[string]string{
		"one empty line":  "---\nmode: flex\n---\n\n## One\n\n> First paragraph.\n>\n> Second paragraph.\n\ntext after\n",
		"two empty lines": "---\nmode: flex\n---\n\n## One\n\n> a\n>\n>\n> b\n\n---\n\n## Two\n\nbody\n",
		"with author":     "---\nmode: flex\n---\n\n## One\n\n> a\n>\n> b\n> -- Someone\n\ntext after\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			want := quoteContents(parseSlides(t, src))
			out, reparsed := transpile(t, src)
			got := quoteContents(reparsed)
			if strings.Join(want, "#") != strings.Join(got, "#") || len(want) == 0 {
				t.Errorf("quotes changed\n before: %q\n after:  %q\n%s", want, got, out)
			}
			again, err := FormatStrict(reparsed)
			if err != nil {
				t.Fatalf("second FormatStrict: %v", err)
			}
			if again != out {
				t.Errorf("not idempotent:\n--- first ---\n%s\n--- second ---\n%s", out, again)
			}
		})
	}
}

// An empty line at the edge of the content cannot be told apart from the blank
// line that ends the element, so it is reported.
func TestFormatStrict_QuoteWithEmptyEdgeLineIsRefused(t *testing.T) {
	for _, content := range []string{"\na", "a\n", "a\n\n"} {
		q := ast.NewQuoteElement(diagnostics.NewPosition(3, 1), content)
		_, err := FormatStrict(chartDoc(q))
		var uerr *UnsupportedElementError
		if !errors.As(err, &uerr) || uerr.NodeType != "quote" {
			t.Errorf("content %q: want an UnsupportedElementError for quote, got %v", content, err)
		}
	}
}

// fmt reports an element it cannot write in English, like the rest of the CLI.
func TestUnsupportedElementErrorIsEnglish(t *testing.T) {
	err := newUnsupported("quote", "reason")
	if got, want := err.Error(), `formatter: cannot represent a "quote" element: reason`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	// A message that fmt shows for a real source.
	_, ferr := FormatStrict(unreadableBlock())
	if ferr == nil || !strings.HasPrefix(ferr.Error(), "formatter: cannot represent a ") {
		t.Errorf("unexpected error text: %v", ferr)
	}
}

// A map closes with `<</map>>`, the terminator MapParser consumes. Written with
// `<<end>>`, that line was left over: a slide warned and dropped it, and the
// document dialect rejected the whole output.
func TestFormatStrict_MapIsClosedWithItsOwnTerminator(t *testing.T) {
	m := ast.NewMapElement(diagnostics.NewPosition(3, 1), "city")
	m.Markers = append(m.Markers, ast.MapMarker{Lat: 37.77, Lng: -122.41, Label: "A"})
	slide, err := FormatStrict(chartDoc(m))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if !strings.Contains(slide, "<</map>>") || strings.Contains(slide, "<<end>>") {
		t.Fatalf("a slide map should close with <</map>>:\n%s", slide)
	}
	_, diags := parser.New(util.NewNoop()).Parse(slide, "t.slidelang")
	for _, d := range diags {
		if d.RuleID == "STRICT003" {
			t.Errorf("the formatted map leaves a line the parser drops: %s", d.String())
		}
	}

	src := "---\nmode: flex\n---\n\n# Doc\n\n<<map type=\"city\">>\nmarker: 37.77, -122.41, \"A\", \"d\", \"blue\"\n<</map>>\n\nafter\n"
	doc, perr := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
	for _, d := range perr {
		if d.IsError() {
			t.Fatalf("does not parse: %s", d.String())
		}
	}
	out, err := FormatDocumentStrict(doc)
	if err != nil {
		t.Fatalf("FormatDocumentStrict: %v", err)
	}
	_, rdiags := parser.New(util.NewNoop()).ParseDocument(out, "d.doclang")
	for _, d := range rdiags {
		if d.IsError() {
			t.Errorf("the strict document does not parse back: %s\n%s", d.String(), out)
		}
	}
}

// The document dialect carries the same inferred image context as a slide.
func TestFlexToStrict_DocumentImageContextSurvives(t *testing.T) {
	src := "---\nmode: flex\n---\n\n# Doc\n\n## Sub\n\n![Logo](logo.png)\n\ntext\n"
	p := parser.New(util.NewNoop())
	doc, diags := p.ParseDocument(src, "d.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("does not parse: %s", d.String())
		}
	}
	want := imageContexts(doc)
	out, err := FormatDocumentStrict(doc)
	if err != nil {
		t.Fatalf("FormatDocumentStrict: %v", err)
	}
	re, rdiags := parser.New(util.NewNoop()).ParseDocument(out, "d.doclang")
	for _, d := range rdiags {
		if d.IsError() {
			t.Fatalf("does not parse back: %s\n%s", d.String(), out)
		}
	}
	got := imageContexts(re)
	if len(want) != 1 || len(got) != 1 || want[0] != got[0] {
		t.Errorf("image context %v before, %v after\n%s", want, got, out)
	}
}

func flexCorpusASTDiffs(t *testing.T, src string) ([]string, string) {
	t.Helper()
	want, _ := buildASTForComparison(t, src, "x.slidelang")
	out, err := FormatStrict(parseSlides(t, src))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	got, _ := buildASTForComparison(t, out, "x.slidelang")
	return diffASTs(want, got), out
}

// A flex block with nested elements transpiles to a strict block with the
// `typed` attribute, and builds to the same AST.
func TestFlexToStrict_TypedBlockKeepsNestedElements(t *testing.T) {
	cases := map[string]string{
		"card":              "---\nmode: flex\n---\n\n## One\n\n:::card\n### Improved performance\nFaster builds.\n- one\n- two\n:::\n",
		"titled details":    "---\nmode: flex\n---\n\n## One\n\n:::details Advanced settings\n### Heading\nbody\n:::\n",
		"title ends typed":  "---\nmode: flex\n---\n\n## One\n\n:::info Dynamically typed\n### Heading\nbody\n:::\n",
		"attribute variant": "---\nmode: flex\n---\n\n## One\n\n:::card{type=\"success\"}\n### Heading\nbody\n:::\n",
		"nested blocks":     "---\nmode: flex\n---\n\n## One\n\n:::tabs\n::: card\n### Inner\ntext\n:::\n:::\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diffs, out := flexCorpusASTDiffs(t, src)
			if len(diffs) != 0 {
				t.Fatalf("the AST changed:\n  %s\n%s", strings.Join(diffs, "\n  "), out)
			}
			if !strings.Contains(out, "typed}") {
				t.Errorf("the block should carry the typed attribute:\n%s", out)
			}
			again, err := FormatStrict(parseSlides(t, out))
			if err != nil {
				t.Fatalf("second FormatStrict: %v", err)
			}
			if again != out {
				t.Errorf("not idempotent:\n--- first ---\n%s\n--- second ---\n%s", out, again)
			}
		})
	}
}

// The marker is written only where strict would otherwise lose the elements.
func TestFormatStrict_TypedMarkerOnlyWhenNeeded(t *testing.T) {
	prose := "---\nmode: strict\n---\n\nSLIDE content\n  title: \"T\"\n  :::info Heads up\n    Just prose.\n  :::\n"
	out, err := FormatStrict(parseSlides(t, prose))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if strings.Contains(out, "typed") {
		t.Errorf("a prose block must not get the marker:\n%s", out)
	}
	table := "---\nmode: strict\n---\n\nSLIDE content\n  title: \"T\"\n  :::info\n    | A | B |\n    |---|---|\n    | 1 | 2 |\n  :::\n"
	out, err = FormatStrict(parseSlides(t, table))
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if strings.Contains(out, "typed") {
		t.Errorf("a block whose table strict already reads must not get the marker:\n%s", out)
	}
}

// A block whose raw content does not read back the same is refused by name,
// whatever the cause. The four-colon form is flex's fence for a block that holds
// other blocks; written with a three-colon closer, its own closing line ended up
// inside the content and the strict reader closed the block early.
func TestFlexToStrict_BlockThatDoesNotReadBackIsRefused(t *testing.T) {
	src := "---\nmode: flex\n---\n\n## One\n\n:::: grid\n::: column\n> a\n>\n> b\n:::\n::: column\nother\n:::\n::::\n"
	_, err := FormatStrict(parseSlides(t, src))
	var uerr *UnsupportedElementError
	if !errors.As(err, &uerr) || uerr.NodeType != "special_block" {
		t.Fatalf("want an UnsupportedElementError for special_block, got %v", err)
	}
}

func TestCheckNestedBlockElements_NoBlocksNeedsNoReadBack(t *testing.T) {
	doc := parseSlides(t, "---\nmode: flex\n---\n\n## One\n\nplain text\n")
	if err := checkNestedBlockElements(doc, nil); err != nil {
		t.Fatalf("a document without ::: blocks must not be refused: %v", err)
	}
}

// The map reader only trims double quotes at the ends of a value, so a quote in
// the middle reads back as written and only an edge quote is refused.
func TestFormatMap_InnerQuotesRoundTripEdgeQuotesAreRefused(t *testing.T) {
	m := ast.NewMapElement(diagnostics.NewPosition(3, 1), "city")
	m.Markers = append(m.Markers, ast.MapMarker{Lat: 1, Lng: 2, Label: "A", Details: `says "hi" twice`})
	out, err := FormatStrict(chartDoc(m))
	if err != nil {
		t.Fatalf("an inner quote must be written: %v", err)
	}
	var got string
	_ = ast.Walk(parseSlides(t, out), func(n ast.Node) error {
		if mm, ok := n.(*ast.MapElement); ok && len(mm.Markers) == 1 {
			got = mm.Markers[0].Details
		}
		return nil
	})
	if got != `says "hi" twice` {
		t.Errorf("details read back as %q\n%s", got, out)
	}

	m.Markers[0].Details = `"quoted"`
	_, err = FormatStrict(chartDoc(m))
	var uerr *UnsupportedElementError
	if !errors.As(err, &uerr) || uerr.NodeType != "map" {
		t.Fatalf("an edge quote should be refused naming map, got %v", err)
	}
}

// A line break inside a map value would end the field in a body that is read line
// by line, and the map read back different with no error. It is refused naming map.
func TestFormatMap_LineBreakInAValueIsRefused(t *testing.T) {
	for _, field := range []string{"label", "details", "color", "size"} {
		m := ast.NewMapElement(diagnostics.NewPosition(3, 1), "city")
		mk := ast.MapMarker{Lat: 1, Lng: 2, Label: "A"}
		switch field {
		case "label":
			mk.Label = "a\nb"
		case "details":
			mk.Details = "a\nb"
		case "color":
			mk.Color = "a\nb"
		case "size":
			mk.Size = "a\r\nb"
		}
		m.Markers = append(m.Markers, mk)
		_, err := FormatStrict(chartDoc(m))
		var uerr *UnsupportedElementError
		if !errors.As(err, &uerr) || uerr.NodeType != "map" {
			t.Errorf("%s: want an UnsupportedElementError for map, got %v", field, err)
		}
	}

	m := ast.NewMapElement(diagnostics.NewPosition(3, 1), "city")
	m.Options = map[string]interface{}{"title": "a\nb"}
	if _, err := FormatStrict(chartDoc(m)); err == nil {
		t.Error("a line break in an option title must be refused")
	}
}

// A fence inside a block keeps its own indentation as the nested code element,
// while the block's content is trimmed line by line. The typed body is written
// with the fence interior as the element holds it, so both views come back.
func TestFlexToStrict_IndentedFenceInsideABlock(t *testing.T) {
	cases := map[string]string{
		"card":          "---\nmode: flex\n---\n\n## One\n\n:::card\n```go\nfunc main() {\n\tx := 1\n  if x > 0 {\n  }\n}\n```\n:::\n",
		"after a head":  "---\nmode: flex\n---\n\n## One\n\n:::tabs\n### Title\n```js\nconst a = {\n  b: 1,\n};\n```\ntext\n:::\n",
		"two fences":    "---\nmode: flex\n---\n\n## One\n\n:::card\n```python\nif x:\n    y = 1\n```\n\n```bash\n  ls -la\n```\n:::\n",
		"nested blocks": "---\nmode: flex\n---\n\n## One\n\n:::tabs\n::: card\n```go\n  x := 1\n```\n:::\n:::\n",
		"blank line":    "---\nmode: flex\n---\n\n## One\n\n:::card\n```go\n  a := 1\n\n  b := 2\n```\n:::\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diffs, out := flexCorpusASTDiffs(t, src)
			if len(diffs) != 0 {
				t.Fatalf("the AST changed:\n  %s\n%s", strings.Join(diffs, "\n  "), out)
			}
			again, err := FormatStrict(parseSlides(t, out))
			if err != nil {
				t.Fatalf("second FormatStrict: %v", err)
			}
			if again != out {
				t.Errorf("not idempotent:\n--- first ---\n%s\n--- second ---\n%s", out, again)
			}
		})
	}
}

// A flex block whose type already carries the word typed inside braces would read
// back as the flag, so writing it would change its type: it is refused naming the
// block, with or without nested elements, and the same for other attributes next to
// it (in flex `{type="x" typed}` is the type `card{type="x"` and the title `typed}`).
func TestFlexToStrict_FlexTypeThatLooksLikeTheFlagIsRefused(t *testing.T) {
	for name, src := range map[string]string{
		"plain body":      "---\nmode: flex\n---\n\n## One\n\n:::card{typed}\nplain\n:::\n",
		"heading body":    "---\nmode: flex\n---\n\n## One\n\n:::card{typed}\n### H\nbody\n:::\n",
		"other attribute": "---\nmode: flex\n---\n\n## One\n\n:::card{type=\"x\" typed}\nplain\n:::\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := FormatStrict(parseSlides(t, src))
			var uerr *UnsupportedElementError
			if !errors.As(err, &uerr) || uerr.NodeType != "special_block" {
				t.Fatalf("want an UnsupportedElementError for special_block, got %v", err)
			}
		})
	}
	// The word in the title is not in the braces of the type: it round-trips.
	diffs, _ := flexCorpusASTDiffs(t, "---\nmode: flex\n---\n\n## One\n\n:::card Foo{typed}\nplain\n:::\n")
	if len(diffs) != 0 {
		t.Errorf("a title with {typed} must round-trip: %v", diffs)
	}
}

// The context of an image is inferred from the text around it, and a markdown
// image inside a block has no IMAGE line to carry a context: property. When the
// strict text infers a different one the block is refused rather than written
// with a context that differs from flex.
func TestFlexToStrict_ImageContextInsideABlockIsKeptOrRefused(t *testing.T) {
	for name, src := range map[string]string{
		"first slide":  "---\nmode: flex\n---\n\n# Deck\n\n:::card\n![A](a.png)\n:::\n",
		"first in box": "---\nmode: flex\n---\n\n## One\n\n:::card\n![A](a.png)\n### H\n:::\n",
		"later slide":  "---\nmode: flex\n---\n\n# Deck\n\n---\n\n## Two\n\ntext\n\n:::card\n### H\n![A](a.png)\n:::\n",
	} {
		t.Run(name, func(t *testing.T) {
			want, _ := buildASTForComparison(t, src, "x.slidelang")
			out, err := FormatStrict(parseSlides(t, src))
			if err != nil {
				var uerr *UnsupportedElementError
				if !errors.As(err, &uerr) || uerr.NodeType != "special_block" {
					t.Fatalf("a refusal must name special_block, got %v", err)
				}
				return
			}
			got, _ := buildASTForComparison(t, out, "x.slidelang")
			if diffs := diffASTs(want, got); len(diffs) != 0 {
				t.Fatalf("written with a different AST:\n  %s\n%s", strings.Join(diffs, "\n  "), out)
			}
		})
	}
}

// A node-id written next to an element nested in a block is part of the AST
// (nodeId) and has to survive the transpile, on the block and on what it holds.
func TestFlexToStrict_TypedBlockKeepsNodeIDs(t *testing.T) {
	cases := map[string]string{
		"on the block":        "---\nmode: flex\n---\n\n## One\n\n<!-- node-id: Box -->\n:::card\n### Heading\nbody\n:::\n",
		"on a nested heading": "---\nmode: flex\n---\n\n## One\n\n:::card\n<!-- node-id: Inner -->\n### Heading\nbody\n:::\n",
		"on nested items":     "---\nmode: flex\n---\n\n## One\n\n<!-- node-id: Box -->\n:::card\n<!-- node-id: Head -->\n### Heading\n<!-- node-id: Code -->\n```go\nx := 1\n```\n<!-- node-id: Body -->\nbody\n:::\n",
		"in a nested block":   "---\nmode: flex\n---\n\n## One\n\n:::tabs\n<!-- node-id: Inner -->\n::: card\n<!-- node-id: Deep -->\n### Inner\ntext\n:::\n:::\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diffs, out := flexCorpusASTDiffs(t, src)
			if len(diffs) != 0 {
				t.Fatalf("the AST changed:\n  %s\n%s", strings.Join(diffs, "\n  "), out)
			}
			if got, want := strings.Count(out, "<!-- node-id: "), strings.Count(src, "<!-- node-id: "); got != want {
				t.Errorf("%d node-id comments written, want %d:\n%s", got, want, out)
			}
			again, err := FormatStrict(parseSlides(t, out))
			if err != nil || again != out {
				t.Errorf("not idempotent (%v):\n--- first ---\n%s\n--- second ---\n%s", err, out, again)
			}
		})
	}
}

// A flex fence with highlighted lines keeps the whole info string as the
// language, and strict reads a CODE header whose second word starts with { or [
// the same way, so the deck transpiles to the same AST.
func TestFlexToStrict_FenceWithHighlightedLines(t *testing.T) {
	for name, src := range map[string]string{
		"braces":  "---\nmode: flex\n---\n\n## One\n\n```python {1,3-5}\na = 1\nb = 2\nc = 3\n```\n",
		"bracket": "---\nmode: flex\n---\n\n## One\n\n```ts [label]\nconst a = 1\n```\n",
	} {
		t.Run(name, func(t *testing.T) {
			diffs, out := flexCorpusASTDiffs(t, src)
			if len(diffs) != 0 {
				t.Fatalf("the AST changed:\n  %s\n%s", strings.Join(diffs, "\n  "), out)
			}
			again, err := FormatStrict(parseSlides(t, out))
			if err != nil || again != out {
				t.Errorf("not idempotent (%v):\n--- first ---\n%s\n--- second ---\n%s", err, out, again)
			}
		})
	}
}

// Any other language with more than one word would read back as a file name.
func TestFormatStrict_LanguageWithSeveralWordsIsRefused(t *testing.T) {
	for _, lang := range []string{"python extra", "python a.py b.py", "ts\t{1}"} {
		c := ast.NewCodeElement(diagnostics.NewPosition(3, 1), lang, "x")
		_, err := FormatStrict(chartDoc(c))
		var uerr *UnsupportedElementError
		if !errors.As(err, &uerr) || uerr.NodeType != "code" {
			t.Errorf("language %q: want an UnsupportedElementError for code, got %v", lang, err)
		}
	}
}

// Fenced code inside a typed block, in the shapes the indentation restore has to
// pair by order and by language: two fences with the same language, different
// languages, fences in the columns of a block and in its tabs, and a source with
// CRLF line endings. Each builds to the same AST and writes stable text.
func TestFlexToStrict_TypedBlockFenceShapes(t *testing.T) {
	cases := map[string]string{
		"two fences, same language":   "---\nmode: flex\n---\n\n## One\n\n:::card\n```go\n  a := 1\n```\ntext\n```go\n    b := 2\n      c := 3\n```\n:::\n",
		"two fences, other languages": "---\nmode: flex\n---\n\n## One\n\n:::card\n```go\n  a := 1\n```\n```js\n    b = 2\n```\n:::\n",
		"fences in columns":           "---\nmode: flex\n---\n\n## One\n\n:::columns\n### Left\n```go\n  a := 1\n```\n### Right\n```go\n    b := 2\n```\n:::\n",
		"fences in tabs":              "---\nmode: flex\n---\n\n## One\n\n:::tabs\n::tab{title=\"A\"}\n```go\n  a := 1\n```\n::\n::tab{title=\"B\"}\n```go\n    b := 2\n```\n::\n:::\n",
		"CRLF line endings":           "---\r\nmode: flex\r\n---\r\n\r\n## One\r\n\r\n:::card\r\n```go\r\n  a := 1\r\n```\r\n:::\r\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diffs, out := flexCorpusASTDiffs(t, src)
			if len(diffs) != 0 {
				t.Fatalf("the AST changed:\n  %s\n%s", strings.Join(diffs, "\n  "), out)
			}
			again, err := FormatStrict(parseSlides(t, out))
			if err != nil || again != out {
				t.Errorf("not idempotent (%v):\n--- first ---\n%s\n--- second ---\n%s", err, out, again)
			}
		})
	}
}

// A fence of four backticks around three inside a block is read with the rule
// of internal/fence (it closes on its ````), so strict gives it back with the
// same AST; before, the ``` inside closed it and strict refused the block.
func TestFlexToStrict_TypedBlockFourBacktickFenceComesBack(t *testing.T) {
	src := "---\nmode: flex\n---\n\n## One\n\n:::card\n````md\n```go\n  x := 1\n```\n````\n:::\n"
	doc := parseSlides(t, src)
	out, err := FormatStrict(doc)
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	again, err := FormatStrict(parseSlides(t, out))
	if err != nil || again != out {
		t.Fatalf("not idempotent (%v):\n%s\n---\n%s", err, out, again)
	}
	if !strings.Contains(out, "```go\n") || !strings.Contains(out, "x := 1") {
		t.Errorf("the fence inside is lost:\n%s", out)
	}
}

// What strict cannot give back is refused by name, never written with a changed
// AST: a code group inside a block (alone or next to a fence of the same
// language, which must not be paired with the group's fences).
func TestFlexToStrict_TypedBlockFenceShapesRefusedByName(t *testing.T) {
	cases := map[string]string{
		"code group alone":      "---\nmode: flex\n---\n\n## One\n\n:::card\n:::code-group\n```go [A]\n  a := 1\n```\n```js [B]\n  b = 2\n```\n:::\n:::\n",
		"code group then fence": "---\nmode: flex\n---\n\n## One\n\n:::card\n:::code-group\n```go [A]\n  a := 1\n```\n```js [B]\n  b = 2\n```\n:::\n```go\n  c := 3\n```\n:::\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := FormatStrict(parseSlides(t, src))
			var uerr *UnsupportedElementError
			if !errors.As(err, &uerr) || uerr.NodeType != "special_block" {
				t.Fatalf("want an UnsupportedElementError for special_block, got %v", err)
			}
		})
	}
}

// Un marcador que vale 0 perdía su línea `value: 0` al formatear, y quedaba
// como uno sin valor. Las dos formas de escribirlo en una lámina la conservan.
func TestFormatStrict_MapKeepsAMarkerValueOfZero(t *testing.T) {
	for name, body := range map[string]string{
		"yaml":   "markers:\n  - lat: 1\n    lng: 2\n    label: \"A\"\n    value: 0\n  - lat: 3\n    lng: 4\n    label: \"B\"\n  - lat: 5\n    lng: 6\n    label: \"C\"\n    value: many",
		"inline": "marker: 1, 2, \"A\", \"\", \"\", 0\nmarker: 3, 4, \"B\"\nmarker: 5, 6, \"C\", \"\", \"\", many",
	} {
		t.Run(name, func(t *testing.T) {
			src := "---\ntitle: T\n---\n\nSLIDE content\n# A\n\n<<map>>\n" + body + "\n<</map>>\n"
			for pass := 1; pass <= 2; pass++ {
				p, diags := parser.New(util.NewNoop()).Parse(src, "t.slidelang")
				for _, d := range diags {
					if d.IsError() {
						t.Fatalf("pass %d does not parse: %s\n%s", pass, d.String(), src)
					}
				}
				markers := firstOfType[*ast.MapElement](t, p).Markers
				if len(markers) != 3 {
					t.Fatalf("pass %d: %d markers, want 3\n%s", pass, len(markers), src)
				}
				for i, want := range []bool{true, false, false} {
					if markers[i].HasValue() != want || markers[i].Value != 0 {
						t.Errorf("pass %d: marker %s has a value: %v, want %v", pass, markers[i].Label, markers[i].HasValue(), want)
					}
				}
				out, err := FormatStrict(p)
				if err != nil {
					t.Fatal(err)
				}
				if got := strings.Count(out, "value: 0"); got != 1 {
					t.Errorf("pass %d: value: 0 written %d times, want 1\n%s", pass, got, out)
				}
				src = out
			}
		})
	}
}
