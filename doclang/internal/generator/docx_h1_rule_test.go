// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// docxH1ParagraphRe parte un document.xml en sus párrafos (<w:p>...</w:p>).
var docxH1ParagraphRe = regexp.MustCompile(`(?s)<w:p>.*?</w:p>`)

func docxHeading1Paragraphs(xml string) []string {
	var out []string
	for _, p := range docxH1ParagraphRe.FindAllString(xml, -1) {
		if strings.Contains(p, `<w:pStyle w:val="Heading1">`) {
			out = append(out, p)
		}
	}
	return out
}

// TestDOCXH1Rule_FollowsTheme: el h1 de una sección lleva bajo él la regla
// de h1 del tema (border-bottom de h1 en el CSS de core), con el grosor, el
// color y el aire de su padding-bottom (0.3em del h1); page-view, que la
// quita con none, no la lleva.
func TestDOCXH1Rule_FollowsTheme(t *testing.T) {
	for theme, want := range map[string]string{
		// 1px solid #c9d0d9; h1 de 1.9em sobre 10.5pt: 0.3em son 5.985pt.
		"professional": `<w:bottom w:val="single" w:sz="6" w:color="C9D0D9" w:space="6"></w:bottom>`,
		// 2px solid #000000; h1 de 2.2em sobre 11pt: 7.26pt. Cada uno con un
		// w:between igual (ver TestDOCXH1Rule_ConsecutiveHeadings).
		"academic":  `<w:bottom w:val="single" w:sz="12" w:color="000000" w:space="7"></w:bottom>`,
		"technical": `<w:bottom w:val="single" w:sz="6" w:color="000000" w:space="6"></w:bottom>`,
		"page-view": "",
	} {
		xml := buildDOCXXML(t, docxThemeSample(), GeneratorOptions{Theme: theme})
		headings := docxHeading1Paragraphs(xml)
		if len(headings) != 1 {
			t.Fatalf("%s: want one Heading1, got %d", theme, len(headings))
		}
		if want == "" {
			if strings.Contains(headings[0], "<w:pBdr>") {
				t.Errorf("%s: the theme draws no h1 rule, but the heading has borders:\n%s", theme, headings[0])
			}
			continue
		}
		if !strings.Contains(headings[0], want) {
			t.Errorf("%s: heading has no %s:\n%s", theme, want, headings[0])
		}
	}
}

// TestDOCXH1Rule_NotOnTitle: el título elevado al bloque de título sigue
// siendo Heading1 pero no lleva la regla (en el HTML .doc-title-block
// .doc-title la quita); el h1 de la sección siguiente sí.
func TestDOCXH1Rule_NotOnTitle(t *testing.T) {
	doc := astSingleSection("Mi Proyecto", "Mi Proyecto")
	second := doc.ContentBlocks[0]
	second.Title = "Segunda"
	doc.ContentBlocks = append(doc.ContentBlocks, second)

	headings := docxHeading1Paragraphs(buildDOCXXML(t, doc, GeneratorOptions{Theme: "professional"}))
	if len(headings) != 2 {
		t.Fatalf("want two Heading1 (the hoisted title and the second section), got %d", len(headings))
	}
	if strings.Contains(headings[0], "<w:pBdr>") || !strings.Contains(headings[0], "Mi Proyecto") {
		t.Errorf("the hoisted title should have no rule:\n%s", headings[0])
	}
	if !strings.Contains(headings[1], "<w:pBdr>") || !strings.Contains(headings[1], "Segunda") {
		t.Errorf("the second section's h1 should have the rule:\n%s", headings[1])
	}
}

// TestDOCXH1Rule_ExternalThemeFallsBackLikeCSS: un tema externo sin las
// variables de la regla toma los respaldos del CSS (3px solid #3498db), y
// uno que la apaga no la lleva.
func TestDOCXH1Rule_ExternalThemeFallsBackLikeCSS(t *testing.T) {
	xml := buildDOCXXML(t, docxThemeSample(), externalOpts(externalThemeVars()))
	if !strings.Contains(xml, `<w:bottom w:val="single" w:sz="18" w:color="3498DB" w:space="`) {
		t.Errorf("want the CSS fallback rule (3px solid #3498db):\n%s", docxHeading1Paragraphs(xml))
	}
	// Sin regla: none, y un valor que el CSS resuelve pero el DOCX no
	// (una función), para no dibujar el respaldo donde el HTML no lo hace.
	for name, value := range map[string]string{
		"--doclang-h1-border":       "none",
		"--doclang-h1-border-color": "rgb(10, 20, 30)",
	} {
		vars := externalThemeVars()
		vars[name] = value
		xml = buildDOCXXML(t, docxThemeSample(), externalOpts(vars))
		if h := docxHeading1Paragraphs(xml); len(h) != 1 || strings.Contains(h[0], "<w:pBdr>") {
			t.Errorf("%s: %s should leave the heading without a rule:\n%s", name, value, h)
		}
	}
}

func TestThemeH1Rule_UnresolvedValues(t *testing.T) {
	for _, vars := range []map[string]string{
		{"--doclang-h1-border-color": "var(--accent)"},
		{"--doclang-h1-border": "calc(1px + 1px) solid"},
	} {
		if got := themeH1Rule(vars, 20); got.Sz != 0 {
			t.Errorf("%v: want no rule, got %+v", vars, got)
		}
	}
	// Ausente o palabra clave global: el respaldo, como el var() del CSS.
	for _, vars := range []map[string]string{nil, {"--doclang-h1-border": "initial"}} {
		if got := themeH1Rule(vars, 20); got.Sz != 18 || got.Color != "3498DB" {
			t.Errorf("%v: want the CSS fallback (3px solid #3498db), got %+v", vars, got)
		}
	}
}

func TestCSSBorderRule(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want docxRule
	}{
		{"1px solid #c9d0d9", docxRule{Style: domain.BorderSingle, Sz: 6, Color: "C9D0D9", SpacePt: 6}},
		{"thin dashed #000", docxRule{Style: domain.BorderDashed, Sz: 6, Color: "000000", SpacePt: 6}},
		{"solid #123456", docxRule{Style: domain.BorderSingle, Sz: 18, Color: "123456", SpacePt: 6}}, // sin grosor: medium, 3px
		{"#123456 1.5pt double", docxRule{Style: domain.BorderDouble, Sz: 12, Color: "123456", SpacePt: 6}},
		{"none transparent", docxRule{}},
		{"1px #c9d0d9", docxRule{}},         // sin estilo: none
		{"1px solid red", docxRule{}},       // solo hexadecimal
		{"1px solid #abc #def", docxRule{}}, // dos colores: inválido
		{"1px 2px solid #abc", docxRule{}},  // dos grosores: inválido
		{"0 solid #abc", docxRule{}},        // grosor 0
		{"1px wavy #abc", docxRule{}},       // palabra desconocida
		{"40px solid #abc", docxRule{Style: domain.BorderSingle, Sz: 96, Color: "AABBCC", SpacePt: 6}}, // Word dibuja hasta 96
	} {
		if got := cssBorderRule(tc.in, 20, 6); got != tc.want {
			t.Errorf("cssBorderRule(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	if got := docxBorderSpacePt(40); got != docxMaxBorderSpacePt {
		t.Errorf("w:space should be capped at %d, got %d", docxMaxBorderSpacePt, got)
	}
}

// TestFixParagraphBorders: los lados de un w:pBdr salen en el orden del
// esquema (docxgo los escribe top, bottom, left, right) y con el aire
// anotado para su juego de bordes; uno sin anotación conserva sus lados.
func TestFixParagraphBorders(t *testing.T) {
	in := `<w:p><w:pPr><w:pBdr>
  <w:top w:val="single" w:sz="4" w:color="F5F7F9"></w:top>
  <w:bottom w:val="single" w:sz="4" w:color="F5F7F9"></w:bottom>
  <w:left w:val="single" w:sz="64" w:color="F5F7F9"></w:left>
  <w:right w:val="single" w:sz="64" w:color="F5F7F9"></w:right>
</w:pBdr></w:pPr></w:p>`
	key := docxBorderSetKey(map[string][2]string{"top": {"4", "F5F7F9"}, "bottom": {"4", "F5F7F9"}, "left": {"64", "F5F7F9"}, "right": {"64", "F5F7F9"}})
	noWarn := func(msg string) { t.Errorf("unexpected warning: %s", msg) }
	got := string(fixParagraphBorders([]byte(in), map[string]docxBorderFix{key: {space: docxBorderSpace{"top": 8, "bottom": 8}}}, noWarn))
	want := `<w:p><w:pPr><w:pBdr>
  <w:top w:val="single" w:sz="4" w:color="F5F7F9" w:space="8"></w:top>
  <w:left w:val="single" w:sz="64" w:color="F5F7F9"></w:left>
  <w:bottom w:val="single" w:sz="4" w:color="F5F7F9" w:space="8"></w:bottom>
  <w:right w:val="single" w:sz="64" w:color="F5F7F9"></w:right>
</w:pBdr></w:pPr></w:p>`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	plain := `<w:pBdr><w:left w:val="single" w:sz="64" w:color="F2F2F2"></w:left></w:pBdr>`
	if got := string(fixParagraphBorders([]byte(plain), nil, noWarn)); got != plain {
		t.Errorf("an ordered, unannotated pBdr changed: %s", got)
	}
}

// TestFixParagraphBorders_Between: con betweenLikeBottom, el w:pBdr lleva
// además un w:between con los atributos y el aire del w:bottom, después de
// él (CT_PBdr: top, left, bottom, right, between, bar).
func TestFixParagraphBorders_Between(t *testing.T) {
	in := `<w:pBdr>
  <w:bottom w:val="single" w:sz="6" w:color="C9D0D9"></w:bottom>
</w:pBdr>`
	key := docxBorderSetKey(map[string][2]string{"bottom": {"6", "C9D0D9"}})
	fixes := map[string]docxBorderFix{key: {space: docxBorderSpace{"bottom": 6}, betweenLikeBottom: true}}
	got := string(fixParagraphBorders([]byte(in), fixes, func(msg string) { t.Errorf("unexpected warning: %s", msg) }))
	want := `<w:pBdr>
  <w:bottom w:val="single" w:sz="6" w:color="C9D0D9" w:space="6"></w:bottom>
  <w:between w:val="single" w:sz="6" w:color="C9D0D9" w:space="6"></w:between>
</w:pBdr>`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestFixParagraphBorders_WarnsWhenLeftAlone: un w:pBdr con un lado
// repetido o con otra cosa adentro se deja como está y con un aviso.
func TestFixParagraphBorders_WarnsWhenLeftAlone(t *testing.T) {
	for _, in := range []string{
		`<w:pBdr><w:bottom w:val="single" w:sz="6"></w:bottom><w:bottom w:val="single" w:sz="6"></w:bottom></w:pBdr>`,
		`<w:pBdr><w:bottom w:val="single" w:sz="6"></w:bottom><w:foo></w:foo></w:pBdr>`,
	} {
		var warnings []string
		got := string(fixParagraphBorders([]byte(in), nil, func(msg string) { warnings = append(warnings, msg) }))
		if got != in || len(warnings) != 1 {
			t.Errorf("%s: want it unchanged with one warning, got %s and %v", in, got, warnings)
		}
	}
}

// TestDOCXH1Rule_ConsecutiveHeadings: dos h1 seguidos, sin párrafo en medio
// (un fragmento de contenido o un TextElement de nivel 1), tienen el mismo
// w:pBdr y Word y LibreOffice los juntan en una caja: sin w:between, el
// primero perdía su regla. Con él, la línea sale entre los dos y bajo el
// último, como el border-bottom de cada h1 en el HTML.
func TestDOCXH1Rule_ConsecutiveHeadings(t *testing.T) {
	doc := newTestAST()
	pos := diagnostics.NewPosition(5, 1)
	doc.ContentBlocks[0].Elements = append(doc.ContentBlocks[0].Elements,
		ast.NewHeadingElement(pos, 1, "Primero", "primero"),
		ast.NewHeadingElement(pos, 1, "Segundo", "segundo"),
		ast.NewTextElement(pos, "Texto."),
	)
	xml := buildDOCXXML(t, doc, GeneratorOptions{Theme: "professional"})
	want := `<w:bottom w:val="single" w:sz="6" w:color="C9D0D9" w:space="6"></w:bottom>
          <w:between w:val="single" w:sz="6" w:color="C9D0D9" w:space="6"></w:between>`
	var found []string
	for _, p := range docxHeading1Paragraphs(xml) {
		if strings.Contains(p, "Primero") || strings.Contains(p, "Segundo") {
			found = append(found, p)
			if !strings.Contains(p, want) {
				t.Errorf("h1 without the rule and its w:between:\n%s", p)
			}
		}
	}
	if len(found) != 2 {
		t.Fatalf("want the two level-1 headings as Heading1, got %d:\n%s", len(found), xml)
	}
}
