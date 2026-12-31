//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"image/color"
	"math/rand"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/renderer"
)

func hardBreaksDeck(caps, body string) string {
	if caps != "" {
		caps = "ast_capabilities: [" + caps + "]\n"
	}
	return "---\ntitle: T\nmode: strict\nvariables:\n  v: \"x<br>y\"\n  w: \"p\\nq\"\n" + caps + "---\nSLIDE content\n  title: \"L\"\n" + body
}

func hardBreaksBody(text string) string {
	return "  TEXT\n    " + text + "\n  POINTS\n    - " + text + "\n      1. " + text + "\n        - " + text + "\n          - " + text +
		"\n  POINTS\n    1. " + text + "\n      - " + text + "\n"
}

var hardBreakTexts = []string{
	"uno<br>dos", "<br>uno<br><br/>dos<BR />",
	"**a<br>b** *c<br>d* ~~e<br>f~~ ==g<br>h==",
	"[a<br>b](https://x.co/) [c<br>d]{.danger} [e<br>f]{lang=fr}",
	"`a<br>b` \\<br> \\\\<br>c", "a<br>- b", "a<br>1. b", "{{v}}<br>{{w}}",
	"![a<br>b](i.png)<br>c",
}

// Una tecla ([..]{.kbd}) se escribe con la letra del código, pero no es código:
// su <br> es un salto. El de un code span, también dentro de una tecla, es texto.
func TestHardBreaksPPTXKeyIsNotCode(t *testing.T) {
	breaks := hardBreaksForTest(t)
	for text, want := range map[string]string{
		"[Ctrl<br>C]{.kbd}":          "Ctrl\nC",
		`[a\<br>b]{.kbd}`:            "a<br>b",
		`[a\\<br> b]{.kbd}`:          "a\\\nb",
		"[`x<br>y`<br>z]{.kbd}":      "x<br>y|\nz",
		"**[a<br>b]{.kbd}** `c<br>`": "a\nb| |c<br>",
	} {
		var got []string
		for _, seg := range pptxSplitParagraph(breaks.Mark(text), breaks) {
			got = append(got, seg.text)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: %q, se esperaba %q", text, got, want)
		}
	}
	_, slide := pptxBuildHTMLAndSlide(t, parseSlideLang(t, hardBreaksDeck("hard-breaks-v1", "  TEXT\n    [Ctrl<br>C]{.kbd}\n")))
	runs := pptxSlideRuns(t, slide)
	want := []delimiterRun{{text: "Ctrl", code: true}, {text: "C", code: true}}
	if got := runs[len(runs)-1].paras[0]; !reflect.DeepEqual(got, want) || bytes.Count(slide, []byte("<a:br")) != 1 {
		t.Errorf("la tecla quedó en %+v", got)
	}
}

// La lámina escribe cada párrafo y cada punto igual que su contentHTML del
// AST, a cualquier nivel, con listas tipadas y sin tipar.
func TestHardBreaksHTMLMatchesContentHTML(t *testing.T) {
	for _, caps := range []string{"hard-breaks-v1", "hard-breaks-v1, nested-list-types-v1"} {
		for _, text := range hardBreakTexts {
			doc := parseSlideLang(t, hardBreaksDeck(caps, hardBreaksBody(text)))
			page, _ := pptxBuildHTMLAndSlide(t, doc)
			renderer.PopulateInlineHTML(doc, doc.FrontMatter.BuildVariables())
			want := doc.ContentBlocks[0].Elements[0].(*ast.TextElement).ContentHTML
			if n := strings.Count(page, "<p>"+want+"</p>"); n != 1 {
				t.Errorf("%s %q: %d párrafos con %q", caps, text, n, want)
			}
			if n := len(regexp.MustCompile(`<li>\s*`+regexp.QuoteMeta(want)).FindAllString(page, -1)); n != 6 {
				t.Errorf("%s %q: %d puntos con %q", caps, text, n, want)
			}
		}
	}
}

// Sin la capability el HTML y el PPTX son los de siempre: el <br> es texto.
func TestHardBreaksNeedTheCapability(t *testing.T) {
	page, slide := pptxBuildHTMLAndSlide(t, parseSlideLang(t, hardBreaksDeck("", hardBreaksBody("uno<br>dos"))))
	if n := strings.Count(page, "uno&lt;br&gt;dos"); n != 7 {
		t.Errorf("HTML: %d textos literales", n)
	}
	if n := bytes.Count(slide, []byte("uno&lt;br&gt;dos")); n != 7 || bytes.Contains(slide, []byte("<a:br")) {
		t.Errorf("PPTX: %d textos literales", n)
	}
}

// Cada salto es un <a:br/> dentro de su párrafo: no abre otro párrafo ni otra
// viñeta. El de una variable con salto es otro; el <br> de su valor es texto.
func TestHardBreaksPPTX(t *testing.T) {
	for _, text := range hardBreakTexts[:8] {
		doc := parseSlideLang(t, hardBreaksDeck("hard-breaks-v1", hardBreaksBody(text)))
		_, slide := pptxBuildHTMLAndSlide(t, doc)
		renderer.PopulateInlineHTML(doc, doc.FrontMatter.BuildVariables())
		want := 7 * strings.Count(doc.ContentBlocks[0].Elements[0].(*ast.TextElement).ContentHTML, "<br>")
		if got := bytes.Count(slide, []byte("<a:br")); got != want {
			t.Errorf("%q: %d <a:br>, se esperaban %d", text, got, want)
		}
		bodies := pptxSlideRuns(t, slide)
		paras := 0
		for _, b := range bodies[1:] {
			paras += len(b.paras)
		}
		if paras != 7 {
			t.Errorf("%q: %d párrafos en el cuerpo", text, paras)
		}
	}
	// El alto cuenta las líneas que abre cada salto: el elemento de abajo no
	// queda encima.
	const y = `<a:off x="457200" y="(\d+)"`
	offsets := func(text string) []string {
		_, slide := pptxBuildHTMLAndSlide(t, parseSlideLang(t, hardBreaksDeck("hard-breaks-v1", "  TEXT\n    "+text+"\n  TEXT\n    b<br>c\n")))
		var out []string
		for _, m := range regexp.MustCompile(y).FindAllStringSubmatch(string(slide), -1) {
			out = append(out, m[1])
		}
		return out
	}
	if a, b := offsets("a"), offsets("a<br>a<br>a"); len(a) != 2 || a[0] != b[0] || a[1] >= b[1] {
		t.Errorf("posiciones %v y %v", a, b)
	}
}

// Un párrafo de puras imágenes separadas por saltos sale como imágenes, una
// debajo de otra.
func TestHardBreaksPPTXImageParagraph(t *testing.T) {
	png := validPNGBytes(t, color.RGBA{R: 255, A: 255})
	parts := pptxBuildParts(t, hardBreaksDeck("hard-breaks-v1", "  TEXT\n    ![a](a.png)<br>![b](b.png)\n"), map[string][]byte{"a.png": png, "b.png": png})
	if n := bytes.Count(parts["ppt/slides/slide1.xml"], []byte("<p:pic>")); n != 2 {
		t.Errorf("%d imágenes", n)
	}

	breaks := hardBreaksForTest(t)
	for text, want := range map[string]string{
		"<br>![a<br>b](a.png) <br/><br> ![b](b<br>.png)<br>": "a b|a.png|b|b<br>.png",
		// Con el salto quitado sí serían imágenes.
		"![a](<br>b.png)":        "",
		"![a](<u v<br>>)":        "",
		`![a](a.png)\<br>`:       "",
		`![a](a.png)\\<br>`:      "",
		"![a](a.png)<br>x":       "",
		"![a](a.png)`<br>`":      "",
		"![a](a.png)![b](<br>c)": "",
	} {
		var got []string
		for _, img := range pptxImageOnlyParagraph(ast.NewTextElement(diagnostics.Position{}, breaks.Mark(text)), breaks) {
			got = append(got, img.Alt, img.Source)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: %q, se esperaba %q", text, got, want)
		}
	}
}

// Con semilla fija: si el párrafo sale como imágenes, son las que el renderer
// encuentra en la fuente sin marcar y el HTML no tiene nada más que ellas y saltos.
func TestHardBreaksPPTXImageParagraphMatchesHTML(t *testing.T) {
	breaks := hardBreaksForTest(t)
	alphabet := []string{
		"![a](a.png)", "![b](<b c.png>)", `![c](c.png "t")`, "![d](javascript:x)", "![a<br>b](d.png)", "![", "[", "]", "](", "](<", ">)", ")", "a.png",
		"<", ">", `"t"`, "{width=30%}", "`", "\\", " ", " ", "\t", "x", "<br>", "<br>", "<br>", "<BR />", `\<br>`, `\\<br>`,
	}
	content := regexp.MustCompile(`<(?:img (?:[^">]|"[^"]*")*|br)>|\s`)
	r := rand.New(rand.NewSource(632))
	images := 0
	for i := 0; i < 60000; i++ {
		var b strings.Builder
		for k := 1 + r.Intn(6); k > 0; k-- {
			b.WriteString(alphabet[r.Intn(len(alphabet))])
		}
		src := b.String()
		marked := breaks.Mark(src)
		found := pptxImageOnlyParagraph(ast.NewTextElement(diagnostics.Position{}, marked), breaks)
		if found == nil {
			continue
		}
		images++
		var got, want []string
		for _, img := range found {
			got = append(got, img.Source)
		}
		for _, link := range renderer.FindInlineLinks(src) {
			if link.Image && !link.Dropped {
				want = append(want, link.Destination)
			}
		}
		page := breaks.HTML(renderer.ProcessInlineMarkdownSecure(marked))
		if strings.Join(got, "\n") != strings.Join(want, "\n") || content.ReplaceAllString(page, "") != "" {
			t.Errorf("%q: %q, se esperaba %q; HTML %q", src, got, want, page)
		}
	}
	t.Logf("%d párrafos de puras imágenes", images)
	if images < 3000 {
		t.Error("los textos no llegan a lo que se prueba")
	}
}

func hardBreaksForTest(t *testing.T) renderer.HardBreaks {
	t.Helper()
	return renderer.NewHardBreaks(parseSlideLang(t, hardBreaksDeck("hard-breaks-v1", "  TEXT\n    a<br>b\n")))
}

// Los espacios pegados a un salto no se escriben, también si están en otro
// segmento; los demás, los de un salto que trae una variable y el content no
// cambian.
func TestHardBreaksPPTXSpacesAroundABreak(t *testing.T) {
	breaks := hardBreaksForTest(t)
	for text, want := range map[string]string{
		"uno<br> dos":                 "uno\ndos",
		"uno \t<br> <br/>  dos":       "uno\n\ndos",
		"**uno ** <br> **dos** x":     "uno|\n|dos| x",
		"a <br>**b** ":                "a\n|b| ",
		"a ** ** <br>b":               "a ** **\nb",
		"`a`<br> `b`":                 "a|\n|b",
		" <br> ":                      "\n",
		"a \n b<br> c":                "a \n b\nc",
		"[Ver](<br>https://x.co/a)":   "[Ver](\nhttps://x.co/a)",
		"[a](u<br>v) \\<br> `x<br>y`": "a| <br> |x<br>y",
	} {
		var got []string
		for _, seg := range pptxSplitParagraph(breaks.Mark(text), breaks) {
			got = append(got, seg.text)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: %q, se esperaba %q", text, got, want)
		}
	}

	doc := parseSlideLang(t, hardBreaksDeck("hard-breaks-v1", "  TEXT\n    uno<br>\n    dos\n"))
	_, slide := pptxBuildHTMLAndSlide(t, doc)
	if got := doc.ContentBlocks[0].Elements[0].(*ast.TextElement).Content; got != "uno<br> dos" {
		t.Errorf("content = %q", got)
	}
	if !bytes.Contains(slide, []byte(">dos</a:t>")) || bytes.Contains(slide, []byte("> dos</a:t>")) {
		t.Errorf("la segunda línea lleva sangría:\n%s", slide)
	}
}

// trimAroundBreaks quita de cs los espacios pegados a un salto, que el HTML
// tiene y el navegador no dibuja.
func trimAroundBreaks(cs []pptxDiffChar) []pptxDiffChar {
	space := func(r rune) bool { return r == ' ' || r == '\t' }
	var out []pptxDiffChar
	for _, c := range cs {
		if c.r == '\n' {
			for len(out) > 0 && space(out[len(out)-1].r) {
				out = out[:len(out)-1]
			}
		}
		if !space(c.r) || len(out) == 0 || out[len(out)-1].r != '\n' {
			out = append(out, c)
		}
	}
	return out
}

// Diferencial con semilla fija: los segmentos del PPTX dicen, carácter por
// carácter y con su formato, lo mismo que el HTML del párrafo, con saltos
// metidos entre los delimitadores que se cruzan.
func TestHardBreaksPPTX_DifferentialAgainstHTML(t *testing.T) {
	breaks := hardBreaksForTest(t)
	alphabet := append([]string{"](", "](", "](<", ">)", ")", ">", `"t"`, "https://x.co/a", "[k<br>c]{.kbd}", "[`k<br>`<br>c]{.kbd}"}, pptxDiffAlphabet...)
	r := rand.New(rand.NewSource(228))
	var checked, failed int
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for k := 1 + r.Intn(12); k > 0; k-- {
			if r.Intn(4) == 0 {
				b.WriteString([]string{"<br>", "<BR/>", `\<br>`, `\\<br>`, "<br><br />"}[r.Intn(5)])
				continue
			}
			b.WriteString(alphabet[r.Intn(len(alphabet))])
		}
		src := strings.TrimSpace(b.String())
		if src == "" || strings.HasPrefix(src, "- ") {
			continue
		}
		marked := breaks.Mark(src)
		page := breaks.HTML(renderer.ProcessInlineMarkdownSecure(marked))
		want, ok := pptxDiffExpected(page)
		if !ok {
			continue
		}
		checked++
		want = trimAroundBreaks(want)
		if got := pptxDiffGot(pptxSplitParagraph(marked, breaks)); !sameDiffChars(got, want) {
			failed++
			if failed <= 10 {
				t.Errorf("%q\n  HTML %q\n  want %s\n  PPTX %s", src, page, pptxDiffString(want), pptxDiffString(got))
			}
		}
	}
	t.Logf("%d comparados, %d distintos", checked, failed)
	if checked < 19000 {
		t.Errorf("solo se compararon %d", checked)
	}
}
