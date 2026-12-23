// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// TestDOCXGenerator_CodeBlock_HasThemeBackground: cada línea de un bloque de
// código lleva el fondo CodeBlockBg del tema. Sin él, el D4D4D4 de
// professional quedaba gris claro sobre blanco.
func TestDOCXGenerator_CodeBlock_HasThemeBackground(t *testing.T) {
	doc := newTestAST()
	block := &doc.ContentBlocks[0]
	block.Elements = append(block.Elements,
		ast.NewCodeElement(diagnostics.NewPosition(6, 1), "go", "package main\n\nfunc main() {}\n"),
	)

	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		style := GetStyleForTheme(theme, newTestLogger())
		xml := buildDOCXXML(t, doc, GeneratorOptions{Theme: theme})
		fill := `<w:shd w:val="clear" w:color="auto" w:fill="` + style.CodeBlockBg + `">`
		// Tres líneas (la vacía incluida, sin la del salto final).
		if n := strings.Count(xml, fill); n != 3 {
			t.Errorf("%s: want 3 shaded code lines with fill %s, got %d", theme, style.CodeBlockBg, n)
		}
	}
}

// TestDOCXGenerator_CodeGroup_HasThemeBackground: los bloques de un grupo de
// código usan el mismo fondo.
func TestDOCXGenerator_CodeGroup_HasThemeBackground(t *testing.T) {
	doc := newTestAST()
	group := ast.NewCodeGroupElement(diagnostics.NewPosition(6, 1))
	group.CodeBlocks = []ast.CodeBlock{
		{Language: "go", Content: "a := 1\nb := 2"},
		{Language: "py", Content: "a = 1"},
	}
	doc.ContentBlocks[0].Elements = append(doc.ContentBlocks[0].Elements, group)

	// El fondo es el del tema (professional), no un color fijo.
	bg := GetStyleForTheme("professional", newTestLogger()).CodeBlockBg
	xml := buildDOCXXML(t, doc, GeneratorOptions{})
	if n := strings.Count(xml, `w:fill="`+bg+`"`); n != 3 {
		t.Errorf("want 3 shaded lines in the code group, got %d", n)
	}
}

// TestDOCXStyles_CodeBlockContrast exige contraste WCAG AA (4.5:1) entre el
// texto y el fondo de los bloques de código en cada tema.
func TestDOCXStyles_CodeBlockContrast(t *testing.T) {
	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		s := GetStyleForTheme(theme, newTestLogger())
		if ratio := contrastRatio(t, s.CodeBlockColor, s.CodeBlockBg); ratio < 4.5 {
			t.Errorf("%s: code block contrast %s on %s = %.2f, want >= 4.5", theme, s.CodeBlockColor, s.CodeBlockBg, ratio)
		}
	}
}

var hexColor = regexp.MustCompile(`^[0-9A-Fa-f]{6}$`)

func contrastRatio(t *testing.T, fg, bg string) float64 {
	t.Helper()
	l1, l2 := relativeLuminance(t, fg), relativeLuminance(t, bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func relativeLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	if !hexColor.MatchString(hex) {
		t.Fatalf("not a hex color: %q", hex)
	}
	channel := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(0) + 0.7152*channel(2) + 0.0722*channel(4)
}

// TestDOCXGenerator_CodeBlock_VerticalPadding: el bloque lleva aire arriba y
// abajo dentro del fondo, como el padding de pre en el HTML. Word no sombrea
// el espaciado de un párrafo, así que el aire es un borde del color del
// fondo arriba y abajo con w:space; todas las líneas llevan los mismos
// cuatro bordes, en el orden del esquema, para que Word las junte en una
// sola caja sin huecos entre líneas.
func TestDOCXGenerator_CodeBlock_VerticalPadding(t *testing.T) {
	doc := newTestAST()
	doc.ContentBlocks[0].Elements = append(doc.ContentBlocks[0].Elements,
		ast.NewCodeElement(diagnostics.NewPosition(6, 1), "bash", "npm run test:smoke\nnpm run build\necho listo\n"),
	)
	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		style := resolveDOCXStyle(theme, GeneratorOptions{Theme: theme}, newTestLogger())
		space, sz := codeBlockVerticalPad(style.BodySizePt)
		bg := style.CodeBlockBg
		want := `<w:pBdr>
          <w:top w:val="single" w:sz="` + strconv.Itoa(sz) + `" w:color="` + bg + `" w:space="` + strconv.Itoa(space) + `"></w:top>
          <w:left w:val="single" w:sz="64" w:color="` + bg + `"></w:left>
          <w:bottom w:val="single" w:sz="` + strconv.Itoa(sz) + `" w:color="` + bg + `" w:space="` + strconv.Itoa(space) + `"></w:bottom>
          <w:right w:val="single" w:sz="64" w:color="` + bg + `"></w:right>
        </w:pBdr>`
		xml := buildDOCXXML(t, doc, GeneratorOptions{Theme: theme})
		if n := strings.Count(xml, want); n != 3 {
			t.Errorf("%s: want the same padded box on the 3 code lines, got %d:\n%s", theme, n, xml)
		}
	}
}

func TestCodeBlockVerticalPad(t *testing.T) {
	for _, tc := range []struct {
		bodyPt    float64
		space, sz int
	}{
		{10.5, 8, 6}, // 0.9 × 0.92 × 10.5 = 8.69pt: 8pt + 6/8pt
		{11, 9, 2},   // 9.11pt: 9pt + el borde más fino de Word
		{12, 9, 7},   // 9.94pt
		{60, 31, 96}, // 49.68pt: w:space y el grosor topan
	} {
		space, sz := codeBlockVerticalPad(tc.bodyPt)
		if space != tc.space || sz != tc.sz {
			t.Errorf("codeBlockVerticalPad(%v) = %d, %d; want %d, %d", tc.bodyPt, space, sz, tc.space, tc.sz)
		}
	}
}

var docxCodeBandToken = regexp.MustCompile(`(?s)<w:p>.*?</w:p>|<w:p [^>]*>.*?</w:p>|</w:tc>`)

// docxCodeBands lee los bloques de código como un programa que abre el DOCX
// (y como los dibuja Word): los párrafos seguidos con el fondo y los bordes
// del código son un solo bloque, y cualquier otro párrafo o el fin de una
// celda lo termina. Devuelve las líneas de cada bloque.
func docxCodeBands(xml, bg string) [][]string {
	var bands [][]string
	open := false
	for _, p := range docxCodeBandToken.FindAllString(xml, -1) {
		if !strings.Contains(p, `w:fill="`+bg+`"`) || !strings.Contains(p, "<w:pBdr>") {
			open = false
			continue
		}
		if !open {
			bands = append(bands, nil)
			open = true
		}
		bands[len(bands)-1] = append(bands[len(bands)-1], docxVisibleText(p))
	}
	return bands
}

func codeGroup(blocks ...ast.CodeBlock) *ast.CodeGroupElement {
	group := ast.NewCodeGroupElement(diagnostics.NewPosition(6, 1))
	group.CodeBlocks = blocks
	return group
}

// TestDOCXGenerator_CodeGroup_SeparatedFromWhatFollows: después del último
// bloque de un grupo va el mismo párrafo separador que después de un bloque
// suelto. Sin él, un bloque justo después del grupo tenía los mismos bordes
// en el párrafo siguiente y Word los juntaba en una sola caja.
func TestDOCXGenerator_CodeGroup_SeparatedFromWhatFollows(t *testing.T) {
	pos := diagnostics.NewPosition(6, 1)
	group := func() ast.Element {
		return codeGroup(
			ast.CodeBlock{Language: "go", Content: "a := 1\nb := 2"},
			ast.CodeBlock{Language: "python", Content: "a = 1"},
		)
	}
	groupBands := [][]string{{"a := 1", "b := 2"}, {"a = 1"}}
	block := ast.NewCodeElement(pos, "bash", "echo uno\necho dos\n")
	callout := ast.NewSpecialBlockElement(pos, "info", "")
	callout.Elements = []ast.Element{group(), block}
	grid := ast.NewGridElement(pos)
	grid.Columns = []ast.ColumnElement{{Elements: []ast.Element{group(), block}}}

	for name, tc := range map[string]struct {
		elems []ast.Element
		want  [][]string
		// spacers son los separadores que se esperan, sin contar el párrafo
		// vacío que cierra cada sección; -1 no los cuenta (un aviso quita
		// los del final y una columna agrega el suyo).
		spacers int
	}{
		"block after the group":   {[]ast.Element{group(), block}, append(groupBands[:2:2], []string{"echo uno", "echo dos"}), 2},
		"group at the end":        {[]ast.Element{group()}, groupBands, 1},
		"group after the block":   {[]ast.Element{block, group()}, [][]string{{"echo uno", "echo dos"}, groupBands[0], groupBands[1]}, 2},
		"two groups":              {[]ast.Element{group(), group()}, append(groupBands[:2:2], groupBands...), 2},
		"empty group":             {[]ast.Element{codeGroup(), block}, [][]string{{"echo uno", "echo dos"}}, 1},
		"inside a callout":        {[]ast.Element{callout}, append(groupBands[:2:2], []string{"echo uno", "echo dos"}), -1},
		"inside a typed column":   {[]ast.Element{grid}, append(groupBands[:2:2], []string{"echo uno", "echo dos"}), -1},
		"text after the group":    {[]ast.Element{group(), ast.NewTextElement(pos, "Fin.")}, groupBands, 1},
		"single block, no groups": {[]ast.Element{block}, [][]string{{"echo uno", "echo dos"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			bg := GetStyleForTheme("professional", newTestLogger()).CodeBlockBg
			xml := buildDOCXXML(t, astWithElements(tc.elems...), GeneratorOptions{})
			if got := docxCodeBands(xml, bg); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("code blocks = %q, want %q", got, tc.want)
			}
			if tc.spacers < 0 {
				return
			}
			spacers := -1 // el que cierra la sección
			for _, p := range docxParagraphPattern.FindAllString(xml, -1) {
				if docxVisibleText(p) == "" && !strings.Contains(p, "<w:pBdr>") {
					spacers++
				}
			}
			if spacers != tc.spacers {
				t.Errorf("got %d spacer paragraphs, want %d:\n%s", spacers, tc.spacers, xml)
			}
		})
	}
}

// TestDOCXGenerator_CodeGroup_SameSpacerAsBlock: el separador de un grupo es
// el de un bloque suelto, con el espacio del tema.
func TestDOCXGenerator_CodeGroup_SameSpacerAsBlock(t *testing.T) {
	pos := diagnostics.NewPosition(6, 1)
	last := func(elem ast.Element) string {
		xml := buildDOCXXML(t, astWithElements(elem, ast.NewTextElement(pos, "Fin.")), GeneratorOptions{})
		paras := docxParagraphPattern.FindAllString(xml, -1)
		for i, p := range paras {
			if docxVisibleText(p) == "Fin." && i > 0 {
				return paras[i-1]
			}
		}
		t.Fatal("no paragraph after the code")
		return ""
	}
	block := last(ast.NewCodeElement(pos, "go", "a := 1"))
	group := last(codeGroup(ast.CodeBlock{Language: "go", Content: "a := 1"}))
	if group != block {
		t.Errorf("spacer after a group:\n%s\nwant the one after a block:\n%s", group, block)
	}
}

// TestDOCXGenerator_CodeSpacer_CompactAtPageEnd: el separador de después de
// un bloque de código queda en un punto cuando cierra el cuerpo o le sigue un
// salto de página o de sección, junto con los párrafos vacíos que haya entre
// los dos. Con su altura normal, un bloque que llenaba la hoja dejaba una en
// blanco. El separador sigue ahí, y si después hay contenido no cambia.
func TestDOCXGenerator_CodeSpacer_CompactAtPageEnd(t *testing.T) {
	pos := diagnostics.NewPosition(6, 1)
	code := ast.NewCodeElement(pos, "go", "a := 1\nb := 2")
	group := codeGroup(ast.CodeBlock{Language: "go", Content: "a := 1\nb := 2"})
	text := ast.NewTextElement(pos, "Texto.")
	section := func(title string, elems ...ast.Element) ast.ContentBlock {
		b := ast.NewContentBlock(pos, "content")
		b.Title, b.Elements = title, elems
		return *b
	}
	ownHeader := func(b ast.ContentBlock) ast.ContentBlock {
		b.HeaderFooterOverride = &ast.ContentBlockHeaderFooterOverride{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "Otro"}}}
		return b
	}
	breakPattern := regexp.MustCompile(`<w:br w:type="page"|<w:sectPr`)

	for kind, elem := range map[string]ast.Element{"block": code, "group": group} {
		grid := ast.NewGridElement(pos)
		grid.Columns = []ast.ColumnElement{{Elements: []ast.Element{elem}}}
		for name, tc := range map[string]struct {
			sections []ast.ContentBlock
			opts     GeneratorOptions
			// want es, por cada párrafo vacío que sigue al código, si queda
			// en un punto.
			want []bool
		}{
			"end of the body":            {[]ast.ContentBlock{section("Uno", elem)}, GeneratorOptions{}, []bool{true}},
			"end of the body in a grid":  {[]ast.ContentBlock{section("Uno", grid)}, GeneratorOptions{}, []bool{true, true}},
			"page break":                 {[]ast.ContentBlock{section("Uno", elem), section("Dos", text)}, GeneratorOptions{PageBreaks: true}, []bool{true, true}},
			"section break":              {[]ast.ContentBlock{section("Uno", elem), ownHeader(section("Dos", text))}, GeneratorOptions{}, []bool{true, true}},
			"text after it":              {[]ast.ContentBlock{section("Uno", elem, text)}, GeneratorOptions{}, []bool{false}},
			"section on the same page":   {[]ast.ContentBlock{section("Uno", elem), section("Dos", text)}, GeneratorOptions{}, []bool{false, false}},
			"text before the page break": {[]ast.ContentBlock{section("Uno", elem, text), section("Dos", text)}, GeneratorOptions{PageBreaks: true}, []bool{false}},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				doc := astWithElements()
				doc.ContentBlocks = tc.sections
				xml := buildDOCXXML(t, doc, tc.opts)
				paras := docxParagraphPattern.FindAllString(xml, -1)
				last := -1
				for i, p := range paras {
					if docxVisibleText(p) == "b := 2" {
						last = i
					}
				}
				if last < 0 {
					t.Fatal("no code in the document")
				}
				var got []bool
				for _, p := range paras[last+1:] {
					if docxVisibleText(p) != "" || breakPattern.MatchString(p) {
						break
					}
					got = append(got, strings.Contains(p, `w:line="20" w:lineRule="exact"`) && !docxSpacingAround.MatchString(p))
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("empty paragraphs after the code, compact = %v, want %v:\n%s", got, tc.want, strings.Join(paras[last:], "\n"))
				}
				// El margen de abajo del código se quita con el separador.
				if margin := docxSpacingAround.MatchString(paras[last]); margin == tc.want[0] {
					t.Errorf("last code line keeps its margin: %v, want %v:\n%s", margin, !tc.want[0], paras[last])
				}
			})
		}
	}
}

// docxSpacingAround es un espacio antes o después de un párrafo mayor que 0.
var docxSpacingAround = regexp.MustCompile(`<w:spacing [^>]*w:(before|after)="[1-9]`)
