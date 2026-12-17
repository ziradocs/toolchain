// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

func TestDOCXGenerator_FinalTableSpacer(t *testing.T) {
	type spacing struct {
		Before string `xml:"before,attr"`
		After  string `xml:"after,attr"`
		Line   string `xml:"line,attr"`
		Rule   string `xml:"lineRule,attr"`
	}
	type block struct {
		name    string
		spacing spacing
		text    string
	}
	table := block{name: "tbl"}
	final := block{name: "p", spacing: spacing{Before: "0", After: "0", Line: "20", Rule: "exact"}}
	regular := block{name: "p", spacing: spacing{After: GetStyleForTheme("professional", newTestLogger()).TextSpaceAfter}}
	section := block{name: "sectPr"}
	pos := diagnostics.NewPosition(7, 1)
	elements := astWithTable().ContentBlocks[0].Elements
	second := elements[len(elements)-1]
	callout := ast.NewSpecialBlockElement(pos, "info", "")
	callout.Elements = []ast.Element{second}
	for _, tc := range []struct {
		name        string
		tail        []ast.Element
		caption     string
		replacement ast.Element
		want        []block
	}{
		{name: "terminal table", want: []block{table, final, section}},
		{name: "directive omitted after the table", tail: []ast.Element{ast.NewDirectiveNode(pos, "notes")}, want: []block{table, final, section}},
		{name: "two consecutive tables", tail: []ast.Element{second}, want: []block{table, regular, table, final, section}},
		{name: "following paragraph", tail: []ast.Element{ast.NewTextElement(pos, "Continúa el texto.")}, want: []block{
			table, regular, {name: "p", spacing: regular.spacing, text: "Continúa el texto."}, section,
		}},
		{name: "following empty paragraph", tail: []ast.Element{ast.NewTextElement(pos, "")}, want: []block{table, regular, regular, section}},
		{name: "caption", caption: "Pie de la tabla.", want: []block{table, {name: "p", spacing: regular.spacing, text: "Pie de la tabla."}, section}},
		{name: "nested table in a callout", replacement: callout, want: []block{
			table, {name: "p", spacing: spacing{After: "0", Line: strconv.Itoa(docxBoxSpaceAfter), Rule: "exact"}}, section,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := astWithTable()
			body := &doc.ContentBlocks[0]
			body.Elements[len(body.Elements)-1].(*ast.TableElement).Caption = tc.caption
			if tc.replacement != nil {
				body.Elements[len(body.Elements)-1] = tc.replacement
			}
			body.Elements = append(body.Elements, tc.tail...)
			data := buildDOCXXML(t, doc, GeneratorOptions{})
			var parsed struct {
				Body struct {
					Blocks []struct {
						XMLName xml.Name
						Spacing spacing  `xml:"pPr>spacing"`
						Text    []string `xml:"r>t"`
					} `xml:",any"`
				} `xml:"body"`
			}
			if err := xml.Unmarshal([]byte(data), &parsed); err != nil {
				t.Fatal(err)
			}
			blocks := parsed.Body.Blocks
			if len(blocks) < len(tc.want) {
				t.Fatalf("too few body blocks for %v", tc.want)
			}
			tail := blocks[len(blocks)-len(tc.want):]
			for i, want := range tc.want {
				got := block{tail[i].XMLName.Local, tail[i].Spacing, strings.Join(tail[i].Text, "")}
				if got != want {
					t.Errorf("body block %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}

func astWithTable() *ast.AST {
	doc := newTestAST()
	table := ast.NewTableElement(diagnostics.NewPosition(6, 1))
	table.Headers = []string{"Formato", "Red", "Total"}
	table.Rows = [][]string{{"HTML", "CDN", "10"}, {"DOCX", "No", "200"}, {"PDF", "No", "3000"}}
	table.ColumnAlign = []string{"", "center", "right"}
	doc.ContentBlocks[0].Elements = append(doc.ContentBlocks[0].Elements, table)
	return doc
}

// TestDOCXGenerator_Table_Styled: encabezado con el fondo del tema que se
// repite en cada página, bordes finos, filas alternas, alineación de la
// tabla Markdown y ancho de la caja de texto.
func TestDOCXGenerator_Table_Styled(t *testing.T) {
	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		s := GetStyleForTheme(theme, newTestLogger())
		xml := buildDOCXXML(t, astWithTable(), GeneratorOptions{Theme: theme})

		if n := strings.Count(xml, `w:fill="`+s.TableHeaderBg+`"`); n != 3 {
			t.Errorf("%s: want 3 header cells filled %s, got %d", theme, s.TableHeaderBg, n)
		}
		if n := strings.Count(xml, "<w:tblHeader></w:tblHeader>"); n != 1 {
			t.Errorf("%s: want the header row repeated (one w:tblHeader), got %d", theme, n)
		}
		if !strings.Contains(xml, "<w:tblBorders>") || !strings.Contains(xml, `w:color="`+s.TableBorderColor+`"`) {
			t.Errorf("%s: table borders missing", theme)
		}
		// Filas de datos 0,1,2: solo la del medio va con banda, en los temas
		// que alternan filas. professional ya no alterna: ninguna fila lleva
		// fondo.
		want := 3
		if !s.TableStripeEnabled {
			want = 0
		}
		if n := strings.Count(xml, `w:fill="`+s.TableStripeBg+`"`); n != want {
			t.Errorf("%s: want %d banded cells, got %d", theme, want, n)
		}
		// La fila de encabezado va alineada abajo, con la regla debajo.
		rule := regexp.MustCompile(`<w:tcBorders>\s*<w:bottom w:val="single" w:sz="12" w:color="` + s.TableHeaderRule + `"></w:bottom>\s*</w:tcBorders>`)
		if n := len(rule.FindAllString(xml, -1)); n != 3 {
			t.Errorf("%s: want the header rule on 3 header cells, got %d", theme, n)
		}
		if n := strings.Count(xml, `<w:vAlign w:val="bottom">`); n != 3 {
			t.Errorf("%s: want 3 header cells aligned to the bottom, got %d", theme, n)
		}
	}

	xml := buildDOCXXML(t, astWithTable(), GeneratorOptions{})
	if n := strings.Count(xml, `<w:jc w:val="center">`); n < 4 {
		t.Errorf("want the centered column (header + 3 rows), got %d centered paragraphs", n)
	}
	if n := strings.Count(xml, `<w:jc w:val="right">`); n != 4 {
		t.Errorf("want the right-aligned column (header + 3 rows), got %d", n)
	}
	// A4 con los márgenes de professional (22mm a los lados): 11906-2×1247
	// = 9412 twips.
	if !strings.Contains(xml, `<w:tblW w:type="dxa" w:w="9412">`) {
		t.Errorf("table width is not the text width:\n%s", xml)
	}
}

func TestDOCXTableColumnWidths_SumToAvailableAndAreBounded(t *testing.T) {
	table := ast.NewTableElement(diagnostics.NewPosition(1, 1))
	table.Headers = []string{"Id", "Descripción"}
	table.Rows = [][]string{{"1", strings.Repeat("palabra ", 50)}}
	widths := docxTableColumnWidths(table, 2, 9000, 22)
	if widths[0]+widths[1] != 9000 {
		t.Errorf("widths %v do not sum to 9000", widths)
	}
	if widths[0] < 9000*6/46 {
		t.Errorf("short column squeezed below its minimum: %v", widths)
	}
}

// TestDOCXStyles_TableHeaderContrast: el texto del encabezado (negrita de
// 11 pt, que WCAG no cuenta como texto grande) llega a 4.5:1 en cada tema.
func TestDOCXStyles_TableHeaderContrast(t *testing.T) {
	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		s := GetStyleForTheme(theme, newTestLogger())
		if r := contrastRatio(t, s.TableHeaderColor, s.TableHeaderBg); r < 4.5 {
			t.Errorf("%s: header %s on %s = %.2f, want >= 4.5", theme, s.TableHeaderColor, s.TableHeaderBg, r)
		}
		if r := contrastRatio(t, s.TextColor, s.TableStripeBg); r < 4.5 {
			t.Errorf("%s: text %s on stripe %s = %.2f, want >= 4.5", theme, s.TextColor, s.TableStripeBg, r)
		}
	}
}

// TestMarkdownGenerator_TableKeepsColumnAlign: el Markdown que emite doclang
// conserva la alineación de la tabla de origen.
func TestMarkdownGenerator_TableKeepsColumnAlign(t *testing.T) {
	got := NewMarkdownGenerator(newTestLogger()).renderElement(astWithTable().ContentBlocks[0].Elements[2])
	if !strings.Contains(got, "| --- | :---: | ---: |") {
		t.Errorf("delimiter row lost the alignment:\n%s", got)
	}
}

// TestDOCXTableColumnWidths_BackendEndpointsHeader es la tabla de endpoints
// de docs/architecture/backend.md (slidelang-app), donde "Método" salía
// partida en "Méto/do": la columna recibía 837 twips por reparto
// proporcional. Ningún encabezado puede quedar más angosto que su palabra
// más larga en negrita a 11 pt.
func TestDOCXTableColumnWidths_BackendEndpointsHeader(t *testing.T) {
	table := ast.NewTableElement(diagnostics.NewPosition(1, 1))
	table.Headers = []string{"Endpoint", "Método", "Descripción", "Rate Limited"}
	table.Rows = [][]string{
		{"`/health`", "GET", "Health check del backend", "❌"},
		{"`/api/presentations/health`", "GET", "Health check SlideLang", "✅"},
		{"`/api/presentations/:id`", "GET", "Obtener presentación desde SlideLang", "✅"},
	}
	const available, size = 9026, 22 // A4 con márgenes de 1", 11 pt
	widths := docxTableColumnWidths(table, 4, available, size)

	sum := 0
	for j, w := range widths {
		sum += w
		if min := docxHeaderMinWidth(table.Headers[j], size); w < min {
			t.Errorf("columna %q: %d twips, menos que los %d de su encabezado", table.Headers[j], w, min)
		}
	}
	if sum != available {
		t.Errorf("widths %v suman %d, want %d", widths, sum, available)
	}
	// "Método": 6 caracteres a 0.62 em de 11 pt más el margen de la celda.
	if widths[1] < 1000 {
		t.Errorf("Método: %d twips, want >= 1000", widths[1])
	}
}

func TestDocxHeaderMinWidth_LongestWord(t *testing.T) {
	// "Rate Limited" se puede partir entre palabras: manda "Limited" (7).
	if a, b := docxHeaderMinWidth("Rate Limited", 22), docxHeaderMinWidth("Limited", 22); a != b {
		t.Errorf("Rate Limited = %d, Limited = %d; want equal", a, b)
	}
	// La tilde no agrega ancho: "Método" mide lo mismo que "Metodo".
	if a, b := docxHeaderMinWidth("Método", 22), docxHeaderMinWidth("Metodo", 22); a != b {
		t.Errorf("Método = %d, Metodo = %d", a, b)
	}
}

// TestDOCXTableColumnWidths_ShortIDColumn: con cinco columnas de texto largo
// la columna de ID recibía 640 twips y Word partía "NFR-SEG-3" en
// "NFR" / "-SEG" / "-3". Una columna con IDs cortos no queda más angosta que
// su ID más largo; las de texto se siguen repartiendo el resto.
func TestDOCXTableColumnWidths_ShortIDColumn(t *testing.T) {
	long := "Reducir el tiempo de atención en ventanilla mediante la automatización del registro"
	table := ast.NewTableElement(diagnostics.NewPosition(1, 1))
	table.Headers = []string{"ID", "Objetivo", "Indicador", "Responsable", "Fuente"}
	table.Rows = [][]string{
		{"OB-1", long, long, long, long},
		{"RF-12", long, long, long, long},
		{"NFR-SEG-3", long, long, long, long},
	}
	const available, size = 9026, 22
	widths := docxTableColumnWidths(table, 5, available, size)
	if min := docxHeaderMinWidth("NFR-SEG-3", size); widths[0] < min {
		t.Errorf("ID column: %d twips, want >= %d (the width of NFR-SEG-3)", widths[0], min)
	}
	sum := 0
	for _, w := range widths {
		sum += w
	}
	if sum != available {
		t.Errorf("widths %v suman %d, want %d", widths, sum, available)
	}
}

// TestDocxIsShortToken: mismos casos que TestTableTokenCellClass de
// core/renderer, porque docxIsShortToken espeja esa regla.
func TestDocxIsShortToken(t *testing.T) {
	for cell, want := range map[string]bool{
		"OB-1":               true,
		" RF-12 ":            true,
		"NFR-SEG-3":          true,
		"NFR-SEG-12":         true,
		"**RF-12**":          true,
		"`US-A01`":           true,
		"A-B-C-D-E":          false,
		"ABCDEFGH-123":       true,
		"ABCDEFGHI-123":      false,
		"2026-11-02":         false,
		"2026-11-02/2026-12": false,
		"co-op":              false,
		"well-known":         false,
		"I/O":                false,
		"https://x.com/a-b":  false,
		"Rf-12":              false,
		"Alta":               false,
		"12":                 false,
		"":                   false,
		"RF-12 y RF-13":      false,
	} {
		if got := docxIsShortToken(cell); got != want {
			t.Errorf("docxIsShortToken(%q) = %v, want %v", cell, got, want)
		}
	}
}

// TestDOCXTableColumnWidths_DatesDoNotGetMinWidth: una tabla de ocho
// columnas de fechas no fija mínimos por token y reparte el ancho entero.
func TestDOCXTableColumnWidths_DatesDoNotGetMinWidth(t *testing.T) {
	table := ast.NewTableElement(diagnostics.NewPosition(1, 1))
	table.Headers = []string{"A", "B", "C", "D", "E", "F", "G", "H"}
	row := make([]string, 8)
	for i := range row {
		row[i] = "2026-11-02/2026-12"
	}
	table.Rows = [][]string{row}
	widths := docxTableColumnWidths(table, 8, 9026, 22)
	sum := 0
	for _, w := range widths {
		sum += w
	}
	if sum != 9026 {
		t.Errorf("widths %v suman %d, want 9026", widths, sum)
	}
}
