// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"math/rand"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

func parseHardBreaks(t *testing.T, mode, caps, body string) *ast.AST {
	t.Helper()
	src := "---\nmode: " + mode + "\nvariables:\n  v: \"x<br>y\"\n  n: 7\n" + caps + "---\n" + body
	doc, diags := parser.New(util.NewNoop()).Parse(src, "f.slidelang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("%s: %s\n%s", mode, d.Message, src)
		}
	}
	vars := doc.FrontMatter.BuildVariables()
	renderer.PopulateInlineHTML(doc, vars)
	renderer.PopulateLangRuns(doc, vars)
	return doc
}

const hardBreaksCaps = "ast_capabilities: [hard-breaks-v1]\n"

// Cada texto, escrito como párrafo y como punto (suelto, anidado y numerado),
// en todos los modos: content queda como se escribió y contentHTML lleva el
// salto. Sin la capability, contentHTML es el de siempre.
func TestHardBreaksContentHTML(t *testing.T) {
	cases := []struct{ text, html string }{
		{"uno<br>dos", "uno<br>dos"},
		{"<br>uno", "<br>uno"},
		{"uno<br>", "uno<br>"},
		{"uno<br/><BR />dos", "uno<br><br>dos"},
		{"**uno<br>dos** y *tres<br>cuatro*", "<strong>uno<br>dos</strong> y <em>tres<br>cuatro</em>"},
		{"[uno<br>dos](https://x.co/<br>)", `<a href="https://x.co/&lt;br&gt;">uno<br>dos</a>`},
		{"[uno<br>dos]{.danger}", `<span class="slidelang-text-danger">uno<br>dos</span>`},
		{"`uno<br>dos`", "<code>uno&lt;br&gt;dos</code>"},
		{`uno\<br>dos`, "uno&lt;br&gt;dos"},
		{`uno\\<br>dos`, `uno\<br>dos`},
		{`uno\\ y dos<br>tres \`, `uno\\ y dos<br>tres \`},
		{"a<br>- b", "a<br>- b"},
		{"a<br>1. b", "a<br>1. b"},
		{"a<br># b", "a<br># b"},
		{"a<br>@notes: b", "a<br>@notes: b"},
		{"a<br>SLIDE content", "a<br>SLIDE content"},
		{"a<br>::: note", "a<br>::: note"},
		{"{{v}}<br>{{n}}", "x&lt;br&gt;y<br>7"},
		// Marcar el salto no vuelve destino lo que no lo era.
		{"[Ver](<br>https://x.co/a)", "[Ver](<br>https://x.co/a)"},
		{"[a](<br>b)", "[a](<br>b)"},
		{"[a](<u v<br>>)", "[a](&lt;u v<br>&gt;)"},
		{`[a](u "t"<br>)`, `<a href="u%20&quot;t&quot;&lt;br&gt;">a</a>`},
		{`[a](u<br>"t")`, `<a href="u&lt;br&gt;&quot;t&quot;">a</a>`},
		{"a<br><script>alert(1)</script>", "a<br>&lt;script&gt;alert(1)&lt;/script&gt;"},
	}
	for _, mode := range []string{"strict", "flex", "flex-full", "auto"} {
		for _, tc := range cases {
			body := "# T\n\n" + tc.text + "\n\n- " + tc.text + "\n  1. " + tc.text + "\n"
			if mode == "strict" {
				body = "SLIDE content\n  title: \"T\"\n  TEXT\n    " + tc.text + "\n  POINTS\n    - " + tc.text + "\n      1. " + tc.text + "\n"
			}
			for _, caps := range []string{hardBreaksCaps, "ast_capabilities: [hard-breaks-v1, nested-list-types-v1]\n", ""} {
				want := tc.html
				if caps == "" {
					want = renderer.ProcessInlineMarkdownSecure(strings.NewReplacer("{{v}}", "x<br>y", "{{n}}", "7").Replace(tc.text))
				}
				doc := parseHardBreaks(t, mode, caps, body)
				var got []string
				_ = ast.Walk(doc, func(n ast.Node) error {
					switch e := n.(type) {
					case *ast.TextElement:
						got = append(got, e.Content, e.ContentHTML)
					case *ast.PointItem:
						got = append(got, e.Content, e.ContentHTML)
					}
					return nil
				})
				if !reflect.DeepEqual(got, []string{tc.text, want, tc.text, want, tc.text, want}) {
					t.Errorf("%s caps=%q %q:\n got %q\nwant %q", mode, caps, tc.text, got, want)
				}
			}
		}
	}
}

// Fuera de un párrafo y de un punto el <br> sigue siendo texto, también en las
// notas del orador, con la capability activa.
func TestHardBreaksOnlyInParagraphsAndPoints(t *testing.T) {
	body := "# T<br>u\n\nuno<br>dos\n\n| a<br>b |\n|---|\n| c<br>d |\n\n> e<br>f\n\n- [ ] g<br>h\n\n::: note\ni<br>j\n\n```go\nx\n```\n:::\n\n@notes: k<br>l\n"
	with, without := parseHardBreaks(t, "flex", hardBreaksCaps, body), parseHardBreaks(t, "flex", "", body)
	if !ast.UsesHardBreaks(with) {
		t.Fatal("no usa la capability")
	}
	block, plain := with.ContentBlocks[0], without.ContentBlocks[0]
	for i, el := range block.Elements {
		if text, ok := el.(*ast.TextElement); ok {
			if text.ContentHTML != "uno<br>dos" {
				t.Errorf("párrafo = %q", text.ContentHTML)
			}
			text.ContentHTML = plain.Elements[i].(*ast.TextElement).ContentHTML
		}
	}
	// Las posiciones cambian: la capability ocupa una línea del frontmatter.
	if with.SchemaVersion != ast.HardBreaksSchemaVersion || without.SchemaVersion != ast.LegacySchemaVersion {
		t.Errorf("versiones %s y %s", with.SchemaVersion, without.SchemaVersion)
	}
	if block.HeadingHTML != plain.HeadingHTML || block.TitleHTML != plain.TitleHTML || len(block.Elements) != len(plain.Elements) {
		t.Errorf("cambió el encabezado: %q %q", block.HeadingHTML, block.TitleHTML)
	}
	html := func(els []ast.Element) (out []string) {
		for _, el := range els {
			switch e := el.(type) {
			case *ast.TextElement:
				out = append(out, e.ContentHTML)
			case *ast.TableElement:
				out = append(out, append(e.HeadersHTML, e.RowsHTML[0]...)...)
			case *ast.QuoteElement:
				out = append(out, e.ContentHTML)
			case *ast.ChecklistElement:
				out = append(out, e.Items[0].ContentHTML)
			case *ast.SpecialBlockElement:
				out = append(out, e.ContentHTML)
				for _, nested := range e.Elements {
					if text, ok := nested.(*ast.TextElement); ok {
						out = append(out, "en el bloque: "+text.ContentHTML)
					}
				}
			case *ast.DirectiveNode:
				out = append(out, e.Name)
			}
		}
		return out
	}
	if a, b := html(block.Elements), html(plain.Elements); !reflect.DeepEqual(a, b) || len(a) < 6 {
		t.Errorf("\n con %q\n sin %q", a, b)
	} else if !strings.Contains(strings.Join(a, "|"), "en el bloque: i&lt;br&gt;j") {
		t.Errorf("falta el párrafo del bloque: %q", a)
	}
}

// Los mismos casos con una imagen, cuya ruta el modo auto reescribe.
func TestHardBreaksDoNotMakeImages(t *testing.T) {
	doc := parseHardBreaks(t, "strict", hardBreaksCaps, "SLIDE content\n  TEXT\n    ![a](<br>b.png) ![a<br>b](c.png) ![a](<br><c.png>)\n")
	want := `![a](<br>b.png) <img src="c.png" alt="a b"> ![a](<br>&lt;c.png&gt;)`
	if got := doc.ContentBlocks[0].Elements[0].(*ast.TextElement).ContentHTML; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// Una variable puede completar un enlace o un código que Mark no vio: ahí el
// <br> es texto, y ninguna marca se queda en el HTML.
func TestHardBreaksInsideWhatAVariableOpens(t *testing.T) {
	doc := parseHardBreaks(t, "strict", hardBreaksCaps, "SLIDE content\n  TEXT\n    a<br>b\n")
	h := renderer.NewHardBreaks(doc)
	vars := map[string]interface{}{"link": "[a](u", "tick": "`", "slash": `C:\`}
	for text, want := range map[string]string{
		`{{link}}<br>v)<br>`:                `<a href="u&lt;br&gt;v">a</a><br>`,
		`{{link}} <br />\<br>)`:             `<a href="u%20&lt;br%20/&gt;\&lt;br&gt;">a</a>`,
		"{{tick}}a<br>\\\\<br>{{tick}}<br>": "<code>a&lt;br&gt;\\\\&lt;br&gt;</code><br>",
		`{{slash}}<br>x`:                    `C:\<br>x`,
	} {
		got := h.HTML(renderer.ProcessTextWithVariablesAndMarkdownSecure(h.Mark(text), vars))
		if got != want {
			t.Errorf("%q\n got %q\nwant %q", text, got, want)
		}
	}
}

func TestHardBreaksLangRunText(t *testing.T) {
	doc := parseHardBreaks(t, "flex", hardBreaksCaps, "# T\n\n[bon<br>jour]{lang=fr} [a<br>b]{lang=123}\n\n- [guten<br>Tag]{lang=de}\n")
	els := doc.ContentBlocks[0].Elements
	text, points := els[0].(*ast.TextElement), els[1].(*ast.PointsElement)
	if !reflect.DeepEqual(text.LangRuns, []ast.LangRun{{Text: "bon jour", Lang: "fr"}}) ||
		!reflect.DeepEqual(points.Items[0].LangRuns, []ast.LangRun{{Text: "guten Tag", Lang: "de"}}) {
		t.Errorf("runs = %+v, %+v", text.LangRuns, points.Items[0].LangRuns)
	}
	if want := []ast.LangRun{{Text: "a b", Lang: "123"}}; !reflect.DeepEqual(text.DiscardedLangRuns, want) {
		t.Errorf("descartados = %q, se esperaba %q", text.DiscardedLangRuns, want)
	}
}

// El Text de un run dice lo mismo que el HTML cuando el código lo abre una
// variable: ahí el <br> es texto, con sus barras.
func TestHardBreaksLangRunTextInVariableCode(t *testing.T) {
	const source = "[x<br>{{tick}}a<br>\\\\<br>b{{tick}}<br>y]{lang=fr} {{tick}}c<br>{{tick}} [d<br>e]{lang=de} [{{tick}}f<br>g{{tick}}]{lang=123}"
	doc := parseHardBreaks(t, "flex", hardBreaksCaps, "# T\n\n"+source+"\n\n- "+source+"\n")
	vars := map[string]interface{}{"tick": "`"}
	ast.ClearRenderedHTML(doc)
	renderer.PopulateInlineHTML(doc, vars)
	renderer.PopulateLangRuns(doc, vars)
	els := doc.ContentBlocks[0].Elements
	text, point := els[0].(*ast.TextElement), els[1].(*ast.PointsElement).Items[0]
	want := []ast.LangRun{{Text: "x `a<br>\\\\<br>b` y", Lang: "fr"}, {Text: "d e", Lang: "de"}}
	discarded := []ast.LangRun{{Text: "`f<br>g`", Lang: "123"}}
	if !reflect.DeepEqual(text.LangRuns, want) || !reflect.DeepEqual(point.LangRuns, want) {
		t.Errorf("runs = %q y %q, se esperaba %q", text.LangRuns, point.LangRuns, want)
	}
	if !reflect.DeepEqual(text.DiscardedLangRuns, discarded) || !reflect.DeepEqual(point.DiscardedLangRuns, discarded) {
		t.Errorf("descartados = %q y %q, se esperaba %q", text.DiscardedLangRuns, point.DiscardedLangRuns, discarded)
	}
	html := `<span lang="fr">x<br><code>a&lt;br&gt;\\&lt;br&gt;b</code><br>y</span>`
	for _, got := range []string{text.ContentHTML, point.ContentHTML} {
		if !strings.Contains(got, html) {
			t.Errorf("html = %q, se esperaba %q", got, html)
		}
	}
}

// En un documento `<br>` ya era un salto: declarar la capability no cambia lo
// que se dibuja.
func TestHardBreaksInDocumentDrawTheSame(t *testing.T) {
	body := "# A\n\nuno<br>dos \\<br> `x<br>y` a\\\nb\n\n- p<br/>q\n  1. r<br>s\n"
	var got []string
	for _, caps := range []string{"", hardBreaksCaps} {
		doc, _ := parser.New(util.NewNoop()).ParseDocument("---\ntitle: d\n"+caps+"---\n"+body, "d.doclang")
		renderer.PopulateInlineHTMLWithOptions(doc, nil, renderer.InlineHTMLOptions{LiteralCode: true})
		var html []string
		_ = ast.Walk(doc, func(n ast.Node) error {
			switch e := n.(type) {
			case *ast.TextElement:
				html = append(html, e.ContentHTML)
			case *ast.PointItem:
				html = append(html, e.ContentHTML)
			}
			return nil
		})
		got = append(got, strings.Join(html, "\n"))
	}
	if got[0] != got[1] || strings.Count(got[0], "<br>") != 4 {
		t.Errorf("sin declarar:\n%s\ndeclarada:\n%s", got[0], got[1])
	}
}

var (
	hardBreakTag     = regexp.MustCompile(`<[a-z/](?:[^">]|"[^"]*")*>`)
	hardBreakLiteral = regexp.MustCompile(`\\*&lt;[bB][rR][ \t]*/?&gt;`)
	hardBreakAlt     = regexp.MustCompile(` alt="[^"]*"`)
)

// hardBreaksFromPlain da el HTML que toca con la capability a partir del que
// sale sin ella: solo cambian los "<br>" que se leen en el texto y en el alt de
// una imagen, con las barras que llevan pegadas.
func hardBreaksFromPlain(html string) string {
	resolve := func(text, lineBreak string) string {
		return hardBreakLiteral.ReplaceAllStringFunc(text, func(m string) string {
			n := strings.IndexByte(m, '&')
			if n%2 == 1 {
				return m[:n/2] + m[n:]
			}
			return m[:n/2] + lineBreak
		})
	}
	var b strings.Builder
	last, code := 0, false
	text := func(s string) {
		if !code {
			s = resolve(s, "<br>")
		}
		b.WriteString(s)
	}
	for _, loc := range hardBreakTag.FindAllStringIndex(html, -1) {
		text(html[last:loc[0]])
		tag := html[loc[0]:loc[1]]
		code = tag == "<code>" || code && tag != "</code>"
		b.WriteString(hardBreakAlt.ReplaceAllStringFunc(tag, func(alt string) string { return resolve(alt, " ") }))
		last = loc[1]
	}
	text(html[last:])
	return b.String()
}

var hardBreakAny = regexp.MustCompile(`\\*(?:<br>|&lt;[bB][rR][ \t]*/?&gt;)`)

// withoutBreaks es html sin sus saltos ni sus "<br>" de texto, con las barras
// pegadas, ni los espacios y las barras de los alt: lo que un salto no puede cambiar.
func withoutBreaks(html string) string {
	html = hardBreakAlt.ReplaceAllStringFunc(html, func(alt string) string {
		return " " + strings.NewReplacer(" ", "", `\`, "").Replace(hardBreakAny.ReplaceAllString(alt, ""))
	})
	return hardBreakAny.ReplaceAllString(html, "")
}

// Propiedad general: un salto no crea, quita ni cambia un enlace, una imagen,
// un destino, un título, código ni un formato, y el texto que se ve es el de
// siempre. Con semilla fija, el HTML con la capability es el que sale sin ella
// salvo sus "<br>".
func TestHardBreaksOnlyChangeVisibleBreaks(t *testing.T) {
	alphabet := []string{
		"](", "](", "](", "](<", ">)", ")", ")", "(", "[", "[", "![", "]", "<", ">", "<u v", `"`, `"t"`, ` "t")`, "'", "'t'", "(t)",
		`\`, `\`, `\\`, "`", "``", "*", "**", "***", "~~", "==", "{.danger}", "{.large}", "{lang=fr}", "{width=30%}",
		"a", "b", "u", "é", " ", " ", "\t", "&", "&lt;", "#x", ":", "https://x.co/a", "mailto:a@b.co", "javascript:x", "i.png",
		"[a](u)", "![a](i.png)", `[a](<u v> "t")`, "<https://x.co>", "\n", "\n- ", "{{n}}",
	}
	breaks := []string{"<br>", "<br>", "<br>", "<BR/>", "<br />", `\<br>`, `\\<br>`, `\\\<Br\t/>`}
	r := rand.New(rand.NewSource(631))
	doc := parseHardBreaks(t, "strict", hardBreaksCaps, "SLIDE content\n  TEXT\n    a<br>b\n")
	h := renderer.NewHardBreaks(doc)
	vars := map[string]interface{}{"n": 7}
	const texts = 20000
	var failed, inexact, links, changed int
	for i := 0; i < texts; i++ {
		var b strings.Builder
		for k := 2 + r.Intn(14); k > 0; k-- {
			if r.Intn(4) == 0 {
				b.WriteString(breaks[r.Intn(len(breaks))])
			} else {
				b.WriteString(alphabet[r.Intn(len(alphabet))])
			}
		}
		src := b.String()
		plain := renderer.ProcessTextWithVariablesAndMarkdownSecure(src, vars)
		got := h.HTML(renderer.ProcessTextWithVariablesAndMarkdownSecure(h.Mark(src), vars))
		if strings.Contains(plain, "<a ") || strings.Contains(plain, "<img ") {
			links++
		}
		if got != plain {
			changed++
		}
		if withoutBreaks(got) != withoutBreaks(plain) {
			if failed++; failed <= 10 {
				t.Errorf("%q\n sin %q\n con %q", src, plain, got)
			}
		}
		if want := hardBreaksFromPlain(plain); got != want {
			if inexact++; inexact <= 10 {
				t.Logf("%q\n   con %q\nespera %q", src, got, want)
			}
		}
	}
	t.Logf("%d textos, %d distintos, %d inexactos; %d con enlace o imagen, %d con saltos", texts, failed, inexact, links, changed)
	// Y cada "<br>" visible se vuelve salto. hardBreaksFromPlain solo se aparta
	// en textos muy raros: código dentro de un alt, una imagen descartada que
	// junta barras que en la fuente estaban separadas, y un enlace que cruza un
	// formato y queda como texto, cuyo destino sigue sin leer saltos.
	if inexact > texts/2000 {
		t.Errorf("%d de %d no llevan los saltos que se esperaban", inexact, texts)
	}
	if links < texts/10 || changed < texts/2 {
		t.Error("los textos no llegan a lo que se prueba")
	}
}
