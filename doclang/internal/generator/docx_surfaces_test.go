// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"encoding/xml"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// docxTopTables son las tablas del cuerpo de document.xml que no están dentro
// de otra, cada una con sus tablas anidadas.
func docxTopTables(doc string) []string {
	var out []string
	depth, start := 0, 0
	for _, m := range regexp.MustCompile(`<w:tbl>|</w:tbl>`).FindAllStringIndex(doc, -1) {
		if doc[m[0]+1] != '/' {
			if depth == 0 {
				start = m[0]
			}
			depth++
			continue
		}
		depth--
		if depth == 0 {
			out = append(out, doc[start:m[1]])
		}
	}
	return out
}

// docxBox es un aviso o una cita (docx_box.go): una tabla de una columna con
// solo el borde izquierdo, la barra.
type docxBox struct {
	bar, xml string
}

// docxRunWith es la primera run de doc cuyo texto es text.
func docxRunWith(doc, text string) string {
	for _, r := range docxRunPattern.FindAllString(doc, -1) {
		if regexp.MustCompile(`<w:t[^>]*>` + regexp.QuoteMeta(text) + `</w:t>`).MatchString(r) {
			return r
		}
	}
	return ""
}

var docxRunPattern = regexp.MustCompile(`(?s)<w:r>.*?</w:r>`)

var docxBoxPattern = regexp.MustCompile(`^<w:tbl>\s*<w:tblPr>\s*<w:tblW [^>]*></w:tblW>\s*<w:tblBorders>\s*<w:left w:val="single" w:sz="18" w:color="([0-9A-F]{6})"></w:left>\s*</w:tblBorders>`)

func docxBoxes(doc string) []docxBox {
	var out []docxBox
	for _, tbl := range docxTopTables(doc) {
		if m := docxBoxPattern.FindStringSubmatch(tbl); m != nil {
			out = append(out, docxBox{bar: m[1], xml: tbl})
		}
	}
	return out
}

// Cada tipo de aviso es un bloque con la barra, el fondo y la tinta de su
// tipo en professional, sin emoji; sin título, la etiqueta del tipo va en
// negritas al principio del mismo párrafo que el texto.
func TestDOCXCallouts_BoxPerType(t *testing.T) {
	kinds := []string{"info", "warning", "danger", "success", "tip"}
	labels := []string{"Información", "Advertencia", "Peligro", "Éxito", "Consejo"}
	var src strings.Builder
	src.WriteString("# Avisos\n\n")
	for _, k := range kinds {
		src.WriteString("::: " + k + "\nTexto de " + k + ".\n:::\n\n")
	}
	for _, theme := range []string{"professional", "academic"} {
		s := GetStyleForTheme(theme, newTestLogger())
		doc, _ := generateDocxFromSource(t, src.String(), GeneratorOptions{Theme: theme})
		boxes := docxBoxes(doc)
		if len(boxes) != len(kinds) {
			t.Fatalf("%s: want %d callout boxes, got %d", theme, len(kinds), len(boxes))
		}
		for i, k := range kinds {
			c, box := s.callout(k), boxes[i]
			ink := c.Ink
			if ink == "" {
				ink = s.TextColor
			}
			if box.bar != c.Bar || !strings.Contains(box.xml, `<w:shd w:val="clear" w:fill="`+c.Bg+`">`) {
				t.Errorf("%s %s: bar %s, want %s with background %s", theme, k, box.bar, c.Bar, c.Bg)
			}
			texts := docxStyledTexts(box.xml)
			if want := labels[i] + ": Texto de " + k + "."; len(texts) != 1 || texts[0] != want {
				t.Errorf("%s %s: paragraphs %q, want [%q]", theme, k, texts, want)
			}
			label := docxRunWith(box.xml, labels[i]+": ")
			if !strings.Contains(label, `<w:b w:val="true">`) || !strings.Contains(label, `<w:color w:val="`+c.Label+`">`) {
				t.Errorf("%s %s: label is not bold in %s", theme, k, c.Label)
			}
			if !strings.Contains(box.xml, `<w:color w:val="`+ink+`"></w:color>`) {
				t.Errorf("%s %s: text is not in %s", theme, k, ink)
			}
		}
		for _, emoji := range []string{"ℹ️", "⚠️", "🚫", "✅", "💡"} {
			if strings.Contains(doc, emoji) {
				t.Errorf("%s: emoji %s still in the callouts", theme, emoji)
			}
		}
	}
}

// Con título, el título va en negritas en su propio renglón. Sin título y
// sin prosa al principio (una lista), la etiqueta va en su propio renglón.
func TestDOCXCallouts_TitleOnItsOwnLine(t *testing.T) {
	src := "# Avisos\n\n::: warning Cuidado con las fechas\nTexto.\n:::\n\n::: tip\n- uno\n- dos\n:::\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	boxes := docxBoxes(doc)
	if len(boxes) != 2 {
		t.Fatalf("want 2 boxes, got %d", len(boxes))
	}
	for i, want := range [][]string{{"Cuidado con las fechas", "Texto."}, {"Consejo", "uno", "dos"}} {
		if got := docxStyledTexts(boxes[i].xml); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("box %d: paragraphs %q, want %q", i, got, want)
		}
		first := docxParagraphPattern.FindString(boxes[i].xml)
		if !strings.Contains(first, `<w:b w:val="true">`) {
			t.Errorf("box %d: the title line is not bold: %s", i, first)
		}
	}
}

// Un encabezado no se queda solo antes de un aviso o una cita: el separador
// de antes del bloque va pegado a él (keepNext) y el de después no. Y el
// primer párrafo de la celda (el título o la etiqueta del aviso) no lleva
// keepNext: ahí Word y LibreOffice lo leen como "la fila va con lo que
// sigue" y mandan el bloque a la hoja siguiente, con el hueco detrás del
// encabezado.
func TestDOCXBoxes_HeadingStaysWithBox(t *testing.T) {
	long := strings.Repeat("palabra ", 1400)
	cases := []struct{ name, src string }{
		{"titled callout", "::: warning Cuidado\nTexto.\n:::\n"},
		{"long titled callout", "::: info Largo\n" + long + "\n:::\n"},
		{"label on its own line", "::: tip\n- uno\n- dos\n:::\n"},
		{"label before code", "::: info\n```bash\nmake\n```\n:::\n"},
		{"untitled prose", "::: danger\nTexto.\n:::\n"},
		{"quote", "> Una cita.\n"},
	}
	for _, c := range cases {
		doc, _ := generateDocxFromSource(t, "# Bloques\n\n## Antes\n\n"+c.src+"\nDespués.\n", GeneratorOptions{Theme: "professional"})
		boxes := docxBoxes(doc)
		if len(boxes) == 0 {
			t.Fatalf("%s: no box", c.name)
		}
		box := boxes[0].xml
		at := strings.Index(doc, box)
		paras := docxParagraphPattern.FindAllString(doc[:at], -1)
		if len(paras) < 2 {
			t.Fatalf("%s: no paragraphs before the box", c.name)
		}
		heading, spacer := paras[len(paras)-2], paras[len(paras)-1]
		if !strings.Contains(heading, "Antes") {
			t.Fatalf("%s: the paragraph before the spacer is not the heading: %s", c.name, heading)
		}
		if !strings.Contains(spacer, `w:lineRule="exact"`) || !strings.Contains(spacer, "<w:keepNext></w:keepNext>") {
			t.Errorf("%s: the spacer before the box is not kept with it: %s", c.name, spacer)
		}
		after := docxParagraphPattern.FindString(doc[at+len(box):])
		if !strings.Contains(after, `w:lineRule="exact"`) || strings.Contains(after, "<w:keepNext></w:keepNext>") {
			t.Errorf("%s: the spacer after the box is kept with the next: %s", c.name, after)
		}
		first := docxParagraphPattern.FindString(box)
		if strings.Contains(first, "<w:keepNext></w:keepNext>") {
			t.Errorf("%s: the first paragraph of the box has keepNext: %s", c.name, first)
		}
	}
}

// Párrafos, listas, código y una tabla de un aviso quedan dentro de un solo
// bloque, en orden; una lista sigue siendo lista nativa.
func TestDOCXCallouts_MixedContentStaysInOneBox(t *testing.T) {
	src := "# Avisos\n\n::: warning Pasos\nPrimero.\n\n- a\n  - b\n- c\n\nSegundo.\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\nTercero.\n\n```bash\nmake\n```\n:::\n\nDespués.\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	boxes := docxBoxes(doc)
	if len(boxes) != 1 {
		t.Fatalf("want 1 box, got %d", len(boxes))
	}
	want := []string{"Pasos", "Primero.", "a", "b", "c", "Segundo.", "A", "B", "1", "2", "Tercero.", "make"}
	if got := docxStyledTexts(boxes[0].xml); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("box paragraphs %q, want %q", got, want)
	}
	if n := strings.Count(boxes[0].xml, "<w:numPr>"); n != 3 {
		t.Errorf("want 3 list paragraphs with numbering in the box, got %d", n)
	}
	if after := doc[strings.LastIndex(doc, "</w:tbl>"):]; !strings.Contains(after, "Después.") {
		t.Errorf("the paragraph after the callout ended up inside it")
	}
}

// Cuarenta avisos uno dentro de otro se generan, con una tabla, código y una
// lista en el más interno, y todo se ve: ningún ancho queda en cero o
// negativo (docxgo rechazaba la celda a los 23 niveles) y ninguna tabla
// anidada es más ancha que lo que deja la celda que la contiene. Antes, con el
// piso de ancho alcanzado, cada aviso medía 720 twips aunque su celda dejara
// menos, se salía un poco a la derecha y unos niveles más adentro (del 20
// con este documento) LibreOffice dejaba la hoja en blanco. Ahora un aviso que ya no cabe va dentro del que
// lo contiene, con su etiqueta.
func TestDOCXBoxes_DeepNestingKeepsPositiveWidths(t *testing.T) {
	const levels = 40
	var src strings.Builder
	src.WriteString("# Anidados\n\n")
	for i := 0; i < levels; i++ {
		src.WriteString("::: info\nNivel " + strconv.Itoa(i) + "\n\n")
	}
	src.WriteString("| Columna A | Columna B |\n|---|---|\n| Celda uno | Celda dos |\n\n")
	src.WriteString("```go\nfmt.Println(\"codigo interno\")\n```\n\n")
	src.WriteString("- Elemento de lista uno\n- Elemento de lista dos\n\n")
	src.WriteString(strings.Repeat(":::\n\n", levels))
	doc, _ := generateDocxFromSource(t, src.String(), GeneratorOptions{Theme: "professional"})
	for i := 0; i < levels; i++ {
		if !strings.Contains(doc, ">Nivel "+strconv.Itoa(i)+"<") {
			t.Errorf("the callout at level %d lost its text", i)
		}
	}
	if n := strings.Count(doc, ">Información: <"); n != levels {
		t.Errorf("want the label of the %d callouts, got %d", levels, n)
	}
	for _, want := range []string{"Columna A", "Celda dos", "codigo interno", "Elemento de lista uno", "Elemento de lista dos"} {
		if !strings.Contains(doc, want) {
			t.Errorf("the innermost callout lost %q", want)
		}
	}
	docxCheckNestedTableWidths(t, doc)
}

// docxCheckNestedTableWidths recorre las tablas de document.xml y exige que
// ningún ancho (tblW, tcW, gridCol) sea cero o negativo, que ninguna tabla
// anidada mida más que el ancho de su celda menos los márgenes de la celda
// (docxBoxCellMargin a cada lado; el generador no los cambia) y que toda
// celda termine en un párrafo, como pide Word.
func docxCheckNestedTableWidths(t *testing.T, doc string) {
	t.Helper()
	type frame struct {
		name      string
		width     int
		lastChild string
	}
	var stack []*frame
	dec := xml.NewDecoder(strings.NewReader(doc))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("document.xml: %v", err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if len(stack) > 0 {
				stack[len(stack)-1].lastChild = el.Name.Local
			}
			stack = append(stack, &frame{name: el.Name.Local})
			switch el.Name.Local {
			case "tblW", "tcW", "gridCol":
			default:
				continue
			}
			var w int
			for _, a := range el.Attr {
				if a.Name.Local == "w" {
					w, _ = strconv.Atoi(a.Value)
				}
			}
			if w <= 0 {
				t.Errorf("%s with width %d", el.Name.Local, w)
			}
			// tc > tcPr > tcW y tbl > tblPr > tblW.
			if el.Name.Local == "tcW" && len(stack) >= 3 && stack[len(stack)-3].name == "tc" {
				stack[len(stack)-3].width = w
			}
			if el.Name.Local == "tblW" && len(stack) >= 3 {
				for i := len(stack) - 4; i >= 0; i-- {
					if stack[i].name != "tc" {
						continue
					}
					if limit := stack[i].width - 2*docxBoxCellMargin; w > limit {
						t.Errorf("nested table %d twips wide in a cell of %d (room for %d)", w, stack[i].width, limit)
					}
					break
				}
			}
		case xml.EndElement:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.name == "tc" && f.lastChild != "p" {
				t.Errorf("a table cell ends with <w:%s>, not with a paragraph", f.lastChild)
			}
		}
	}
}

// Un aviso o una cita que ya no caben como tabla van dentro del bloque que los
// contiene: el aviso con su etiqueta, la cita con su cursiva, que no alcanza
// al texto del bloque de afuera. Su texto va sobre el fondo del bloque de
// afuera, no sobre el suyo, así que se mide ahí: en academic la etiqueta de
// una advertencia (A16000) da menos de 4.5:1 sobre el fondo de un aviso de
// información (E6F4FF).
func TestDOCXBoxes_DeepNestingInlinesTheInnermostBlocks(t *testing.T) {
	const levels = 30
	var src strings.Builder
	src.WriteString("# Anidados\n\n")
	for i := 0; i < levels; i++ {
		src.WriteString("::: info\nNivel " + strconv.Itoa(i) + "\n\n")
	}
	src.WriteString("::: warning\nCuidado adentro\n:::\n\nDespués de la cita\n\n")
	src.WriteString(strings.Repeat(":::\n\n", levels))
	runRe := regexp.MustCompile(`(?s)<w:r>(.*?)</w:r>`)
	textRe := regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`)
	colorRe := regexp.MustCompile(`<w:color w:val="([0-9A-Fa-f]{6})"`)
	italicOn := regexp.MustCompile(`<w:i(?: w:val="(?:true|1|on)")?\s*/?>`)
	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		tree := parseDocLang(t, src.String())
		// Una cita no se escribe dentro de un ":::" en la fuente: se pone en
		// el AST, en el aviso más interno, entre el de advertencia y el texto.
		var innermost *ast.SpecialBlockElement
		for elems := tree.ContentBlocks[0].Elements; ; {
			var next *ast.SpecialBlockElement
			for _, e := range elems {
				if b, ok := e.(*ast.SpecialBlockElement); ok && b.BlockType == "info" {
					next = b
				}
			}
			if next == nil {
				break
			}
			innermost, elems = next, next.Elements
		}
		if innermost == nil || len(innermost.Elements) < 2 {
			t.Fatalf("the innermost callout is not where the test expects it")
		}
		quote := ast.NewQuoteElement(diagnostics.NewPosition(1, 1), "Cita adentro")
		innermost.Elements = append(innermost.Elements[:len(innermost.Elements)-1], quote, innermost.Elements[len(innermost.Elements)-1])
		out := filepath.Join(t.TempDir(), "out.docx")
		if err := New(newTestLogger()).Generate(tree, out, GeneratorOptions{Format: "docx", Theme: theme}); err != nil {
			t.Fatalf("%s: Generate: %v", theme, err)
		}
		doc := docxDocumentXML(t, out)
		if !strings.Contains(doc, ">Advertencia: <") || !strings.Contains(doc, "Cuidado adentro") {
			t.Errorf("%s: the innermost warning lost its label or its text", theme)
		}
		italic := map[string]bool{}
		color := map[string]string{}
		for _, r := range runRe.FindAllStringSubmatch(doc, -1) {
			for _, m := range textRe.FindAllStringSubmatch(r[1], -1) {
				italic[m[1]] = italicOn.MatchString(r[1])
				if c := colorRe.FindStringSubmatch(r[1]); c != nil {
					color[m[1]] = c[1]
				}
			}
		}
		if !italic["Cita adentro"] {
			t.Errorf("%s: the innermost quote lost its italics", theme)
		}
		inner := "Nivel " + strconv.Itoa(levels-1)
		for _, text := range []string{inner, "Después de la cita", "Cuidado adentro", "Advertencia: "} {
			if italic[text] {
				t.Errorf("%s: %q came out in italics: the quote's italics leaked out of it", theme, text)
			}
		}
		paper := docxPaperColor
		if bg := GetStyleForTheme(theme, newTestLogger()).CalloutInfo.Bg; bg != "" {
			paper = "#" + bg
		}
		for _, text := range []string{inner, "Advertencia: ", "Cuidado adentro", "Cita adentro", "Después de la cita"} {
			if c, ok := color[text]; ok && !contrastAtLeast(c, paper, docxMinBodyRatio) {
				t.Errorf("%s: %q in %s on the info background %s, under %.1f:1", theme, text, c, paper, docxMinBodyRatio)
			}
		}
		docxCheckNestedTableWidths(t, doc)
	}
}

// docxBoxRows da, por cada fila de la tabla de afuera de un bloque, el texto
// de sus párrafos en orden ("" el vacío) y "[tabla]" donde va una tabla
// anidada.
func docxBoxRows(box string) [][]string {
	flat := "<w:tbl>" + regexp.MustCompile(`(?s)<w:tbl>.*?</w:tbl>`).ReplaceAllString(strings.TrimPrefix(box, "<w:tbl>"), "[tabla]")
	var rows [][]string
	for _, r := range regexp.MustCompile(`(?s)<w:tr>.*?</w:tr>`).FindAllString(flat, -1) {
		var parts []string
		for _, m := range regexp.MustCompile(`(?s)\[tabla\]|<w:p>.*?</w:p>`).FindAllString(r, -1) {
			if m == "[tabla]" {
				parts = append(parts, m)
				continue
			}
			var text strings.Builder
			for _, x := range regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`).FindAllStringSubmatch(m, -1) {
				text.WriteString(x[1])
			}
			parts = append(parts, text.String())
		}
		rows = append(rows, parts)
	}
	return rows
}

// El aire que dejan los renderers después de una tabla, un bloque de código
// o una lista no se queda en el bloque: ni una fila de puro párrafo vacío
// después de una tabla anidada, ni un párrafo vacío al final de una fila.
func TestDOCXBoxes_NoLeftoverAir(t *testing.T) {
	const table = "| A | B |\n|---|---|\n| 1 | 2 |\n"
	cases := []struct {
		name, body string
		want       [][]string
	}{
		{"tabla al final", "Texto.\n\n" + table, [][]string{{"Información: Texto."}, {"", "[tabla]", ""}}},
		{"tabla y texto", "Texto.\n\n" + table + "\nFin.\n", [][]string{{"Información: Texto."}, {"", "[tabla]", ""}, {"", "Fin."}}},
		{"código al final", "Texto.\n\n```bash\nmake\n```\n", [][]string{{"Información: Texto.", "make"}}},
		{"lista al final", "Texto.\n\n- a\n- b\n", [][]string{{"Información: Texto.", "a", "b"}}},
	}
	for _, c := range cases {
		doc, _ := generateDocxFromSource(t, "# Avisos\n\n::: info\n"+c.body+":::\n\nDespués.\n", GeneratorOptions{Theme: "professional"})
		boxes := docxBoxes(doc)
		if len(boxes) != 1 {
			t.Fatalf("%s: want 1 box, got %d", c.name, len(boxes))
		}
		got := docxBoxRows(boxes[0].xml)
		if len(got) != len(c.want) {
			t.Errorf("%s: rows %q, want %q", c.name, got, c.want)
			continue
		}
		for i := range got {
			if strings.Join(got[i], "|") != strings.Join(c.want[i], "|") {
				t.Errorf("%s: row %d is %q, want %q", c.name, i, got[i], c.want[i])
			}
		}
	}
}

// Una celda de un bloque termina en un párrafo, también la que lleva una
// tabla anidada (Word la rechaza si termina en una tabla).
func TestDOCXBoxes_CellsEndWithParagraph(t *testing.T) {
	src := "# Avisos\n\n::: info\n| A | B |\n|---|---|\n| 1 | 2 |\n:::\n\n> Cita.\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	if len(docxBoxes(doc)) != 2 {
		t.Fatalf("want 2 boxes")
	}
	if regexp.MustCompile(`</w:tbl>\s*</w:tc>`).MatchString(doc) {
		t.Errorf("a table cell ends with a table")
	}
}

// Una cita es un bloque con la barra del color de borde de cita, sin fondo
// en professional, con el texto en cursiva en el color de cita; una lista de
// la cita queda dentro del mismo bloque.
func TestDOCXQuote_Box(t *testing.T) {
	s := GetStyleForTheme("professional", newTestLogger())
	src := "# Cita\n\n> Abre con un párrafo.\n>\n> - Primer punto.\n> - Segundo punto.\n>\n> Y cierra.\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	boxes := docxBoxes(doc)
	if len(boxes) != 1 {
		t.Fatalf("want 1 quote box, got %d", len(boxes))
	}
	box := boxes[0]
	if box.bar != s.QuoteBorderColor || strings.Contains(box.xml, "<w:shd") {
		t.Errorf("quote bar %s (want %s), shading present: %v", box.bar, s.QuoteBorderColor, strings.Contains(box.xml, "<w:shd"))
	}
	want := []string{"Abre con un párrafo.", "Primer punto.", "Segundo punto.", "Y cierra."}
	if got := docxStyledTexts(box.xml); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("quote paragraphs %q, want %q", got, want)
	}
	runs := docxRunPattern.FindAllString(box.xml, -1)
	for _, r := range runs {
		if !strings.Contains(r, "<w:i ") && !strings.Contains(r, "<w:i>") {
			t.Errorf("quote run is not italic: %s", r)
		}
		if !strings.Contains(r, `<w:color w:val="`+s.QuoteColor+`">`) {
			t.Errorf("quote run is not in %s: %s", s.QuoteColor, r)
		}
	}
	if n := strings.Count(box.xml, "<w:numPr>"); n != 2 {
		t.Errorf("want the 2 list items inside the quote box, got %d", n)
	}
}

// El bloque de título: el título (con su markdown inline y sus variables,
// como en el HTML) y una sola línea "Autor · Fecha" en el color de texto
// secundario.
func TestDOCXTitleBlock_MetaLineAndInlineMarkdown(t *testing.T) {
	s := GetStyleForTheme("professional", newTestLogger())
	src := "---\ntitle: \"Informe *final* de {{author}}\"\nauthor: \"Equipo\"\ndate: \"2026-12-10\"\n---\n\n# Resumen\n\nTexto.\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	paras := docxParagraphPattern.FindAllString(doc, 2)
	texts := docxStyledTexts(strings.Join(paras, ""))
	if len(texts) != 2 || texts[0] != "Informe final de Equipo" || texts[1] != "Equipo · 2026-12-10" {
		t.Fatalf("title block = %q", texts)
	}
	if !strings.Contains(docxRunWith(paras[0], "final"), `<w:i w:val="true">`) {
		t.Errorf("*final* is not italic in the title: %s", paras[0])
	}
	if strings.Contains(paras[0], `<w:jc w:val="center">`) {
		t.Errorf("the title is centered; the HTML and PDF align it left")
	}
	if !strings.Contains(paras[1], `<w:color w:val="`+s.TextLightColor+`">`) {
		t.Errorf("meta line not in %s: %s", s.TextLightColor, paras[1])
	}
	if strings.Contains(doc, "Por:") {
		t.Errorf("the old \"Por:\" author line is still there")
	}
}

// Una columna no es más angosta que su palabra más larga mientras quepan:
// en la tabla de un informe, "Administración" y "Pendiente" salían
// partidas.
func TestDOCXTable_LongWordsDoNotSplit(t *testing.T) {
	var src strings.Builder
	src.WriteString("# Tabla\n\n| Folio | Operación | Área | Monto (MXN) | Estatus |\n|---|---|---|--:|---|\n")
	for i := 0; i < 6; i++ {
		src.WriteString("| OP-10" + strconv.Itoa(i) + " | Conciliación bancaria de noviembre con un texto largo | Administración | 48,200 | Pendiente |\n")
	}
	doc, _ := generateDocxFromSource(t, src.String(), GeneratorOptions{Theme: "professional"})
	var widths []int
	for _, m := range regexp.MustCompile(`<w:gridCol w:w="(\d+)">`).FindAllStringSubmatch(doc, -1) {
		w, _ := strconv.Atoi(m[1])
		widths = append(widths, w)
	}
	if len(widths) != 5 {
		t.Fatalf("want 5 grid columns, got %v", widths)
	}
	half, _ := strconv.Atoi(resolveDOCXStyle("professional", GeneratorOptions{Theme: "professional"}, newTestLogger()).FontSizeBase)
	for col, word := range map[int]string{2: "Administración", 4: "Pendiente"} {
		if need := docxWordMinWidth(word, half, docxBodyCharEm); widths[col] < need {
			t.Errorf("column %d is %d twips, narrower than %q (%d)", col, widths[col], word, need)
		}
	}
}

// Los avisos y las citas de un tema externo toman sus colores de
// --doclang-callout-* (antes que --doclang-alert-*) y de
// --doclang-blockquote-* (antes que --doclang-quote-*); un fondo
// "transparent" es sin fondo.
func TestDOCXExternalTheme_CalloutAndQuoteVariables(t *testing.T) {
	vars := map[string]string{
		"--doclang-callout-warning-bg":     "#fff8e1",
		"--doclang-callout-warning-color":  "#5d4037",
		"--doclang-callout-warning-border": "#b26a00",
		"--doclang-alert-warning-bg":       "#eeeeee",
		"--doclang-alert-warning-color":    "#111111",
		"--doclang-alert-warning-border":   "#222222",
		"--doclang-blockquote-border":      "#888888",
		"--doclang-quote-border":           "#123456",
		"--doclang-blockquote-color":       "#333333",
		"--doclang-blockquote-bg":          "transparent",
		"--doclang-quote-bg":               "#f0f0f0",
	}
	s := styleFromThemeVariables(vars, newTestLogger())
	if got := s.CalloutWarning; got != (DOCXCallout{Bar: "B26A00", Bg: "FFF8E1", Ink: "5D4037", Label: "5D4037"}) {
		t.Errorf("warning callout = %+v", got)
	}
	if s.QuoteBorderColor != "888888" || s.QuoteColor != "333333" || s.QuoteBg != "" {
		t.Errorf("quote = %s/%s/%q", s.QuoteBorderColor, s.QuoteColor, s.QuoteBg)
	}
	// Una barra de menos de 3:1 contra el papel o una tinta de menos de 4.5:1
	// contra su fondo se quedan con las de professional.
	pro := GetStyleForTheme("professional", newTestLogger())
	weak := styleFromThemeVariables(map[string]string{
		"--doclang-callout-info-border": "#dddddd",
		"--doclang-callout-info-bg":     "#ffffff",
		"--doclang-callout-info-color":  "#aaaaaa",
	}, newTestLogger())
	if weak.CalloutInfo != pro.CalloutInfo {
		t.Errorf("weak info callout = %+v, want professional %+v", weak.CalloutInfo, pro.CalloutInfo)
	}
	// Un fondo oscuro con su texto claro se lee entre sí, pero no con los
	// vínculos ni el código en línea del documento (los de professional en
	// un tema oscuro): se queda el bloque de professional.
	dark := styleFromThemeVariables(map[string]string{
		"--doclang-alert-info-bg":    "#1e3a5f",
		"--doclang-alert-info-color": "#dbeafe",
		"--doclang-quote-bg":         "#2b303b",
		"--doclang-quote-color":      "#e5e9f0",
		"--doclang-link-color":       "#88c0d0",
	}, newTestLogger())
	if dark.CalloutInfo != pro.CalloutInfo || dark.QuoteBg != pro.QuoteBg || dark.QuoteColor != pro.QuoteColor {
		t.Errorf("dark surfaces = %+v, quote %q/%s; want professional", dark.CalloutInfo, dark.QuoteBg, dark.QuoteColor)
	}

	doc, _ := generateDocxFromSource(t, "# A\n\n::: warning\nTexto.\n:::\n\n> Cita.\n", externalOpts(vars))
	boxes := docxBoxes(doc)
	if len(boxes) != 2 || boxes[0].bar != "B26A00" || !strings.Contains(boxes[0].xml, `w:fill="FFF8E1"`) || boxes[1].bar != "888888" || strings.Contains(boxes[1].xml, "<w:shd") {
		t.Errorf("external callout and quote boxes = %+v", boxes)
	}
}

// Un encabezado dentro de un aviso está en una celda, donde docxgo no pone
// marcadores: recibe el suyo y un vínculo interno llega a él.
func TestDOCXCallouts_NestedHeadingAnchor(t *testing.T) {
	src := "# Uno\n\nVer [la sub](#sub-del-aviso).\n\n::: info Con encabezado\n### Sub del aviso\n\nTexto.\n:::\n"
	for name, opts := range map[string]GeneratorOptions{"plain": {}, "toc and numbering": {TOC: true, Numbering: true}} {
		doc, _ := generateDocxFromSource(t, src, opts)
		var anchor string
		for _, l := range docxLinks(doc) {
			if l.text == "la sub" {
				anchor = l.attrs["w:anchor"]
			}
		}
		if anchor == "" {
			t.Errorf("%s: the link to the nested heading is not internal", name)
			continue
		}
		boxes := docxBoxes(doc)
		if len(boxes) != 1 || !strings.Contains(boxes[0].xml, `w:name="`+anchor+`"`) {
			t.Errorf("%s: bookmark %s is not on the heading inside the callout", name, anchor)
		}
		if n := strings.Count(doc, `w:name="`+anchor+`"`); n != 1 {
			t.Errorf("%s: bookmark %s appears %d times", name, anchor, n)
		}
	}
}

// docxChildOrder es el orden de los hijos de los elementos que este
// generador escribe, según el esquema de WordprocessingML (ECMA-376,
// CT_PPrBase, CT_PBdr, CT_TcPr, CT_TcBorders, CT_TblPr, CT_TblBorders).
var docxChildOrder = map[string][]string{
	"pPr":        {"pStyle", "keepNext", "keepLines", "pageBreakBefore", "framePr", "widowControl", "numPr", "suppressLineNumbers", "pBdr", "shd", "tabs", "suppressAutoHyphens", "kinsoku", "wordWrap", "overflowPunct", "topLinePunct", "autoSpaceDE", "autoSpaceDN", "bidi", "adjustRightInd", "snapToGrid", "spacing", "ind", "contextualSpacing", "mirrorIndents", "suppressOverlap", "jc", "textDirection", "textAlignment", "textboxTightWrap", "outlineLvl", "divId", "cnfStyle", "rPr", "sectPr", "pPrChange"},
	"pBdr":       {"top", "left", "bottom", "right", "between", "bar"},
	"tcPr":       {"cnfStyle", "tcW", "gridSpan", "hMerge", "vMerge", "tcBorders", "shd", "noWrap", "tcMar", "textDirection", "tcFitText", "vAlign", "hideMark"},
	"tcBorders":  {"top", "left", "start", "bottom", "right", "end", "insideH", "insideV", "tl2br", "tr2bl"},
	"tblPr":      {"tblStyle", "tblpPr", "tblOverlap", "bidiVisual", "tblStyleRowBandSize", "tblStyleColBandSize", "tblW", "jc", "tblCellSpacing", "tblInd", "tblBorders", "shd", "tblLayout", "tblCellMar", "tblLook"},
	"tblBorders": {"top", "left", "start", "bottom", "right", "end", "insideH", "insideV"},
}

// Los hijos de pPr, pBdr, tcPr, tcBorders, tblPr y tblBorders van en el
// orden del esquema en un documento con avisos, citas, código y tablas
// (Word rechaza el archivo si no). LibreOffice lo tolera, así que esta
// prueba cubre lo que el render no ve.
func TestDOCXSurfaces_XMLChildOrder(t *testing.T) {
	src := "---\ntitle: \"Superficies del **documento**\"\nauthor: Equipo\ndate: 2026-12-10\n---\n\n# Uno\n\n" +
		"::: warning Pasos\nPrimero.\n\n- a\n  - b\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n```bash\nmake\n```\n:::\n\n" +
		"::: info\nSin título.\n:::\n\n> Cita.\n>\n> - punto\n\n```go\nfunc main() {}\n```\n\n| Clave | Valor |\n|---|--:|\n| Administración | 1 |\n"
	for _, theme := range []string{"professional", "academic", "technical", "page-view"} {
		doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: theme, TOC: true})
		dec := xml.NewDecoder(strings.NewReader(doc))
		type frame struct {
			name string
			last int
		}
		var stack []frame
		checked := 0
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", theme, err)
			}
			switch el := tok.(type) {
			case xml.StartElement:
				if n := len(stack); n > 0 {
					if order, ok := docxChildOrder[stack[n-1].name]; ok {
						idx := -1
						for i, name := range order {
							if name == el.Name.Local {
								idx = i
							}
						}
						switch {
						case idx < 0:
							t.Errorf("%s: unexpected <%s> in <%s>", theme, el.Name.Local, stack[n-1].name)
						case idx < stack[n-1].last:
							t.Errorf("%s: <%s> after <%s> in <%s>", theme, el.Name.Local, order[stack[n-1].last], stack[n-1].name)
						default:
							stack[n-1].last = idx
						}
						checked++
					}
				}
				stack = append(stack, frame{name: el.Name.Local})
			case xml.EndElement:
				stack = stack[:len(stack)-1]
			}
		}
		if checked == 0 {
			t.Errorf("%s: nothing checked", theme)
		}
	}
}

// La etiqueta, el título y todo el texto de un aviso (vínculos, código en
// línea y un encabezado incluidos) se leen sobre el fondo del aviso, a
// 4.5:1 o más, en los cuatro temas integrados. En academic, technical y
// page-view la etiqueta tomaba el color de la barra: FF9800 sobre FFF3E0
// daba 1.97:1.
func TestDOCXCallouts_LabelAndTextContrast(t *testing.T) {
	var src strings.Builder
	src.WriteString("# Avisos\n\n")
	for _, k := range []string{"info", "warning", "danger", "success", "tip"} {
		src.WriteString("::: " + k + "\nTexto con [vínculo](https://example.com), `código` y **negritas**.\n:::\n\n")
		src.WriteString("::: " + k + " Título del aviso\n### Encabezado dentro\n\nTexto.\n\n- punto con [vínculo](https://example.com)\n:::\n\n")
	}
	colorPattern := regexp.MustCompile(`<w:color w:val="([0-9A-F]{6})">`)
	fillPattern := regexp.MustCompile(`<w:tcPr>\s*<w:tcW [^>]*></w:tcW>\s*<w:shd w:val="clear" w:fill="([0-9A-F]{6})">`)
	textPattern := regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`)
	for _, theme := range embeddedDOCXThemes {
		doc, _ := generateDocxFromSource(t, src.String(), GeneratorOptions{Theme: theme})
		boxes := docxBoxes(doc)
		if len(boxes) != 10 {
			t.Fatalf("%s: want 10 boxes, got %d", theme, len(boxes))
		}
		for _, box := range boxes {
			m := fillPattern.FindStringSubmatch(box.xml)
			if m == nil {
				t.Fatalf("%s: callout without background", theme)
			}
			bg := m[1]
			checked := 0
			for _, r := range docxRunPattern.FindAllString(box.xml, -1) {
				text := textPattern.FindStringSubmatch(r)
				if text == nil || strings.TrimSpace(text[1]) == "" {
					continue
				}
				fg := "000000" // sin color: el automático de Word, negro
				if c := colorPattern.FindStringSubmatch(r); c != nil {
					fg = c[1]
				}
				if !contrastAtLeast(fg, "#"+bg, docxMinBodyRatio) {
					t.Errorf("%s: %q in %s on %s is under 4.5:1", theme, text[1], fg, bg)
				}
				checked++
			}
			if checked < 3 {
				t.Errorf("%s: only %d runs checked in a box", theme, checked)
			}
		}
	}
}

// Un aviso o una cita corto no se parte entre hojas (cantSplit en su
// fila); uno largo, o con tabla o código adentro, sí se parte: una fila que
// no se parte y es más alta que la hoja se recorta en Word.
func TestDOCXBoxes_CantSplitOnlyWhenShort(t *testing.T) {
	long := strings.Repeat("palabra ", 1400)
	cases := []struct {
		name, src string
		keep      bool
	}{
		{"short callout", "::: info\nUn párrafo corto.\n\nOtro.\n:::\n", true},
		{"short quote", "> Una cita corta.\n", true},
		{"long quote", "> " + long + "\n", false},
		{"long callout", "::: warning\n" + long + "\n:::\n", false},
		{"many paragraphs", "::: info\n" + strings.Repeat("Uno.\n\n", 8) + ":::\n", false},
		{"with code", "::: tip\nCorto.\n\n```bash\nmake\n```\n:::\n", false},
		{"with table", "::: info\n| A | B |\n|---|---|\n| 1 | 2 |\n:::\n", false},
	}
	for _, c := range cases {
		doc, _ := generateDocxFromSource(t, "# Bloques\n\n"+c.src, GeneratorOptions{Theme: "professional"})
		boxes := docxBoxes(doc)
		if len(boxes) != 1 {
			t.Fatalf("%s: want 1 box, got %d", c.name, len(boxes))
		}
		// Solo la fila de afuera: las tablas anidadas llevan su propio
		// cantSplit de siempre.
		outer := boxes[0].xml
		for _, inner := range docxTopTables(outer[len("<w:tbl>") : len(outer)-len("</w:tbl>")]) {
			outer = strings.Replace(outer, inner, "", 1)
		}
		if got := strings.Contains(outer, "<w:cantSplit>"); got != c.keep {
			t.Errorf("%s: cantSplit %v, want %v", c.name, got, c.keep)
		}
	}
}

// Una cita sin texto ("> " sola) no dibuja nada, ni bloque ni separadores.
func TestDOCXQuote_EmptyDrawsNothing(t *testing.T) {
	with, _ := generateDocxFromSource(t, "# Cita\n\nAntes.\n\n> \n\nDespués.\n", GeneratorOptions{Theme: "professional"})
	without, _ := generateDocxFromSource(t, "# Cita\n\nAntes.\n\nDespués.\n", GeneratorOptions{Theme: "professional"})
	if len(docxBoxes(with)) != 0 {
		t.Errorf("an empty quote drew a box")
	}
	if with != without {
		t.Errorf("an empty quote changed the document")
	}
}

// Una columna angosta no lleva la sangría de celda (40 columnas miden 216
// twips y la sangría dejaría el ancho de texto negativo); una ancha sí.
func TestDOCXTable_NarrowColumnsHaveNoCellIndent(t *testing.T) {
	var head, sep, row strings.Builder
	for i := 0; i < 40; i++ {
		head.WriteString("| c ")
		sep.WriteString("|---")
		row.WriteString("| x ")
	}
	src := "# Tabla\n\n" + head.String() + "|\n" + sep.String() + "|\n" + row.String() + "|\n\n| A | B |\n|---|---|\n| 1 | 2 |\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	tables := docxTopTables(doc)
	if len(tables) != 2 {
		t.Fatalf("want 2 tables, got %d", len(tables))
	}
	indent := `<w:ind w:left="60" w:right="60">`
	if strings.Contains(tables[0], indent) {
		t.Errorf("40 narrow columns got the cell indent")
	}
	if n := strings.Count(tables[1], indent); n != 4 {
		t.Errorf("wide columns: want the cell indent in 4 cells, got %d", n)
	}
}

// Una palabra de más de media página (una URL, un identificador largo) no
// fija el ancho de su columna: en una tabla Link|Code el código se llevaba
// 6643 de 9026 twips y la URL salía en seis renglones.
func TestDOCXTable_HugeWordsDoNotTakeTheTable(t *testing.T) {
	src := "# Tabla\n\n| Link | Code |\n|:--|--:|\n| [https://ejemplo.com/una/ruta/muy/larga/que/no/se/parte/facilmente](https://ejemplo.com/una/ruta/muy/larga) | `una_funcion_con_nombre_larguisimo_que_no_se_parte()` |\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	var widths []int
	for _, m := range regexp.MustCompile(`<w:gridCol w:w="(\d+)">`).FindAllStringSubmatch(doc, -1) {
		w, _ := strconv.Atoi(m[1])
		widths = append(widths, w)
	}
	if len(widths) != 2 || widths[0] != widths[1] {
		t.Errorf("Link|Code widths = %v, want two equal columns", widths)
	}
}
