// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// keepNextRows son las filas de datos de la tabla tbl (desde 1) cuyas celdas
// van con la fila que sigue. Falla si van unas celdas sí y otras no.
func keepNextRows(t *testing.T, tbl string) []int {
	t.Helper()
	var kept []int
	for i, row := range docxRowPattern.FindAllString(tbl, -1)[1:] {
		switch n := strings.Count(row, "<w:keepNext>"); n {
		case 0:
		case strings.Count(row, "<w:tc>"):
			kept = append(kept, i+1)
		default:
			t.Errorf("row %d: keepNext in %d of %d cells", i+1, n, strings.Count(row, "<w:tc>"))
		}
	}
	return kept
}

// keepNextTexts son los párrafos del cuerpo que van con el que sigue, sin los
// encabezados, que lo traen de su estilo. Una imagen sale como "[img]".
func keepNextTexts(doc string) []string {
	kept := []string{}
	for _, p := range docxParagraphPattern.FindAllString(doc, -1) {
		if !strings.Contains(p, "<w:keepNext>") {
			continue
		}
		text := docxVisibleText(p)
		if strings.Contains(p, "<w:drawing>") {
			text = "[img]"
		}
		kept = append(kept, text)
	}
	return kept
}

func keepTableSource(rows int, first string) string {
	var b strings.Builder
	b.WriteString("| a | b |\n|---|---|\n")
	for i := 1; i <= rows; i++ {
		cell := "x"
		if i == 1 && first != "" {
			cell = first
		}
		fmt.Fprintf(&b, "| r%d | %s |\n", i, cell)
	}
	return b.String()
}

func seq(from, to int) []int {
	var out []int
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}

// Una tabla corta va en una sola hoja; una larga se parte, sin dejar sola la
// primera fila ni la última.
func TestDOCXKeep_Table(t *testing.T) {
	long := strings.Repeat("Texto que ocupa varios renglones en su celda. ", 12)
	for _, tc := range []struct {
		name, src, page string
		want            []int
	}{
		{"one row", keepTableSource(1, ""), "", nil},
		{"two rows", keepTableSource(2, ""), "", []int{1}},
		{"six rows", keepTableSource(6, ""), "", seq(1, 5)},
		{"last one that fits in a third of the page", keepTableSource(8, ""), "", seq(1, 7)},
		{"first one that does not", keepTableSource(9, ""), "", []int{1, 8}},
		{"long", keepTableSource(30, ""), "", []int{1, 29}},
		{"long with a tall first row", keepTableSource(30, long), "", []int{29}},
		{"few rows, one of them tall", keepTableSource(3, strings.Repeat(long, 2)), "", nil},
		{"shorter page", keepTableSource(7, ""), "A5", []int{1, 6}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := generateDocxFromSource(t, "# T\n\nAntes.\n\n"+tc.src+"\nDespués.\n", GeneratorOptions{Theme: "professional", DefaultPageSize: tc.page})
			tables := docxDataTables(doc)
			if len(tables) != 1 {
				t.Fatalf("want 1 table, got %d", len(tables))
			}
			if got := keepNextRows(t, tables[0].xml); !slices.Equal(got, tc.want) {
				t.Errorf("rows kept with the next one = %v, want %v", got, tc.want)
			}
		})
	}
}

// LibreOffice deja de dibujar filas cuando el encabezado queda al pie de la
// hoja amarrado a una fila con cantSplit y siguen más (ver
// TestDOCXTableHeader_StaysWithFirstRow). Ninguna fila amarrada al encabezado
// lo lleva, salvo en una tabla que va entera en una hoja, y la última no va con
// lo que sigue de la tabla.
func TestDOCXKeep_TableRowsNotLostInLibreOffice(t *testing.T) {
	for _, n := range []int{1, 2, 3, 6, 8, 9, 14, 60} {
		doc, _ := generateDocxFromSource(t, "# T\n\nAntes.\n\n"+keepTableSource(n, "")+"\nDespués.\n", GeneratorOptions{Theme: "professional"})
		rows := docxRowPattern.FindAllString(docxDataTables(doc)[0].xml, -1)
		if len(rows) != n+1 {
			t.Fatalf("%d rows: got %d with the header", n, len(rows))
		}
		for i, row := range rows {
			splits := i == 1 || (i == 2 && n > 8) // con 9 filas ya se parte
			if got, want := strings.Contains(row, "<w:cantSplit>"), !splits; got != want {
				t.Errorf("%d rows: row %d: cantSplit = %v, want %v", n, i, got, want)
			}
		}
		if !strings.Contains(rows[0], "<w:keepNext>") {
			t.Errorf("%d rows: the header does not go with the first row", n)
		}
		if strings.Contains(rows[n], "<w:keepNext>") {
			t.Errorf("%d rows: the last row goes with what follows the table", n)
		}
	}
}

// Dentro de un aviso la tabla va en una fila de la caja: solo el encabezado
// lleva keepNext, como antes, y una lista ninguno.
func TestDOCXKeep_NotInsideBoxes(t *testing.T) {
	doc, _ := generateDocxFromSource(t, "# T\n\n:::info\nAviso.\n\n"+keepTableSource(4, "")+"\n- uno\n- dos\n- tres\n:::\n\n> Cita.\n>\n> - uno\n> - dos\n> - tres\n", GeneratorOptions{Theme: "professional"})
	tables := docxDataTables(doc)
	if len(tables) != 1 {
		t.Fatalf("want 1 table, got %d", len(tables))
	}
	if got := keepNextRows(t, tables[0].xml); len(got) > 0 {
		t.Errorf("rows kept inside a box: %v", got)
	}
	// La primera fila se puede partir: si no, LibreOffice no dibujaba la tabla
	// en algunas posiciones de la hoja.
	for i, row := range docxRowPattern.FindAllString(tables[0].xml, -1) {
		if got, want := strings.Contains(row, "<w:cantSplit>"), i > 1; got != want {
			t.Errorf("row %d: cantSplit = %v, want %v", i, got, want)
		}
	}
	// Los dos vacíos son el aire de antes de cada caja (docxSpacer).
	if got, want := keepNextTexts(doc), []string{"", "a", "b", ""}; !slices.Equal(got, want) {
		t.Errorf("kept paragraphs = %q, want %q", got, want)
	}
}

func TestDOCXKeep_List(t *testing.T) {
	items := func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "%d. i%d\n", i, i)
		}
		return b.String()
	}
	kept := func(n int) []string {
		out := []string{}
		for i := 1; i <= n; i++ {
			out = append(out, fmt.Sprintf("i%d", i))
		}
		return out
	}
	tall := strings.Repeat("Texto que ocupa varios renglones de la hoja y no deja solo al elemento. ", 8)
	code := "\n```bash\nls\npwd\n```\n"
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"nested", "1. uno\n   - a\n   - b\n2. dos\n3. tres\n", []string{"uno", "a", "b", "dos"}},
		{"one item", "- uno\n", []string{}},
		{"checklist", "- [ ] uno\n- [x] dos\n- [ ] tres\n", []string{"☐ uno", "☑ dos"}},
		{"ten items", items(10), kept(9)},
		{"eleven items", items(11), []string{"i1", "i10"}},
		{"long with tall ends", "1. " + tall + "\n" + "2. b\n3. c\n4. d\n5. e\n6. f\n7. g\n8. h\n9. i\n10. j\n11. " + tall + "\n", []string{}},
		{"two lists", "- uno\n- dos\n\nTexto.\n\n- tres\n- cuatro\n", []string{"uno", "tres"}},
		{"colon before code", "1. uno\n2. dos\n3. corre esto:\n" + code, []string{"uno", "dos", "corre esto:", "ls"}},
		{"colon before a code group", "1. uno\n2. corre esto:\n\n:::code-group\n```bash [npm]\nls\npwd\n```\n:::\n", []string{"uno", "corre esto:", "▸ npm", "ls"}},
		{"code without colon", "1. uno\n2. dos\n3. corre esto\n" + code, []string{"uno", "dos", "ls"}},
		{"colon before a paragraph", "1. uno\n2. dos:\n\nTexto.\n", []string{"uno"}},
		{"long with colon before code", items(11) + "12. corre esto:\n" + code, []string{"i1", "i11", "corre esto:", "ls"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := generateDocxFromSource(t, "# T\n\nAntes:\n\n"+tc.src, GeneratorOptions{Theme: "professional"})
			if got := keepNextTexts(doc); !slices.Equal(got, tc.want) {
				t.Errorf("kept paragraphs = %q, want %q", got, tc.want)
			}
		})
	}
}

// Una lista corta va entera con lo que presenta su último elemento, aunque sea
// alto. Si no caben juntos en la hoja, no se parte: lo que sigue pasa solo.
func TestDOCXKeep_ListBeforeSomethingTall(t *testing.T) {
	dir := t.TempDir()
	for name, height := range map[string]int{"media.png": 500, "alta.png": 780} {
		if err := os.WriteFile(filepath.Join(dir, name), pngOfSize(t, 300, height), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	steps := func(n int) string {
		var b strings.Builder
		for i := 1; i < n; i++ {
			fmt.Fprintf(&b, "%d. i%d\n", i, i)
		}
		fmt.Fprintf(&b, "%d. fin:\n\n", n)
		return b.String()
	}
	code := "```\n" + strings.Repeat("x\n", codeBlockKeepTogetherMaxLines) + "```\n"
	for _, tc := range []struct {
		name, src string
		want      []string // los elementos que van con el que sigue
	}{
		{"two steps and a figure", steps(2) + "![f](media.png)\n", []string{"i1", "fin:"}},
		{"three steps and the longest code", steps(3) + code, []string{"i1", "i2", "fin:"}},
		{"seven steps and the longest code", steps(7) + code, []string{"i1", "i2", "i3", "i4", "i5", "i6", "fin:"}},
		{"one step and a figure that fits", steps(1) + "![f](alta.png)\n", []string{"fin:"}},
		{"list and figure do not fit in a page", steps(7) + "![f](alta.png)\n", []string{"i1", "i2", "i3", "i4", "i5", "i6"}},
		{"long list, same figure", steps(12) + "![f](alta.png)\n", []string{"i1", "i11", "fin:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := generateDocxFromSource(t, "# T\n\nAntes:\n\n"+tc.src, GeneratorOptions{Theme: "professional", AssetRoot: dir, SourceDir: dir})
			got := slices.DeleteFunc(keepNextTexts(doc), func(s string) bool { return s == "x" })
			if !slices.Equal(got, tc.want) {
				t.Errorf("kept items = %q, want %q", got, tc.want)
			}
		})
	}
}

// El primer par de una lista que se parte cuenta los encabezados de antes y lo
// que ya va con su segundo elemento: una cadena más alta que la hoja dejaba una
// hoja casi vacía.
func TestDOCXKeep_FirstPairBeforeATallImage(t *testing.T) {
	dir := t.TempDir()
	for name, height := range map[string]int{"fig.png": 420, "alta.png": 740} {
		if err := os.WriteFile(filepath.Join(dir, name), pngOfSize(t, 300, height), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first := strings.TrimSpace(strings.Repeat("Texto de varios renglones. ", 12))
	for _, tc := range []struct {
		image string
		want  []string
	}{
		{"fig.png", []string{first, "dos", "cinco"}},
		{"alta.png", []string{"dos", "cinco"}},
	} {
		src := "# T\n\n## Uno\n\n### Dos\n\n- " + first + "\n- dos\n- ![f](" + tc.image + ")\n- cuatro\n- cinco\n- seis\n"
		doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional", AssetRoot: dir, SourceDir: dir})
		if got := keepNextTexts(doc); !slices.Equal(got, tc.want) {
			t.Errorf("%s: kept paragraphs = %q, want %q", tc.image, got, tc.want)
		}
	}
}

// El alto estimado cuenta los saltos de línea, el corte después de un guion y
// la imagen como el alto de su renglón.
func TestDOCXKeep_EstimatedHeight(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "i.png"), pngOfSize(t, 60, 60), 0o644); err != nil {
		t.Fatal(err)
	}
	const imageTwips = 60 * 15 // a 96 puntos por pulgada
	for _, tc := range []struct {
		text         string
		lines, image int
	}{
		{"uno", 1, 0},
		{"uno<br>dos<br>tres", 3, 0},
		{"[uno<br>dos<br>tres](https://example.com)", 3, 0},
		{"aaaaa bbbbbbb-ccccccc ddddd", 2, 0},
		{"aaaaa bbbbbbbcccccccc ddddd", 3, 0},
		{"uno ![i](i.png)", 0, imageTwips},
	} {
		g := NewDOCXGenerator(newTestLogger(), dir)
		out := filepath.Join(t.TempDir(), "o.docx")
		if err := g.Generate(parseDocLang(t, "# T\n\n"+tc.text+"\n"), out, GeneratorOptions{Theme: "professional", AssetRoot: dir, SourceDir: dir}); err != nil {
			t.Fatal(err)
		}
		if len(g.keep.prose) != 1 {
			t.Fatalf("%q: want 1 paragraph, got %d", tc.text, len(g.keep.prose))
		}
		for p := range g.keep.prose {
			line := 0
			for _, r := range p.Runs() {
				line = max(line, g.style.BodyLineTwips, docxRenderedHalfPoints(r.Size())*12)
			}
			got := g.docxParagraphTwips(p, 2000) - p.SpacingBefore() - p.SpacingAfter()
			if want := tc.lines*line + tc.image; got != want {
				t.Errorf("%q: height = %d twips, want %d", tc.text, got, want)
			}
		}
	}
}

// El párrafo que presenta una figura va con ella.
func TestDOCXKeep_FigureLead(t *testing.T) {
	dir := t.TempDir()
	for name, height := range map[string]int{"fig.png": 200, "alta.png": 2000} {
		if err := os.WriteFile(filepath.Join(dir, name), pngOfSize(t, 300, height), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	long := strings.TrimSpace(strings.Repeat("Un párrafo largo llena buena parte de la hoja antes de la figura. ", 40))
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"last paragraph only", "Uno.\n\nDos.\n\n![f](fig.png)\n\nTres.\n", []string{"Dos."}},
		{"list item", "- uno\n- dos\n\n![f](fig.png)\n", []string{"uno", "dos"}},
		{"right after the heading", "## Sub\n\n![f](fig.png)\n", []string{}},
		{"two figures", "Uno.\n\n![f](fig.png)\n\n![g](fig.png)\n", []string{"Uno."}},
		{"figure that fills the page", "Uno.\n\n![f](alta.png)\n", []string{}},
		{"long paragraph", long + "\n\n![f](fig.png)\n", []string{}},
		{"heading with only an image", "Uno.\n\n## ![x](fig.png)\n\nDos.\n", []string{}},
		{"item with only an image", "- ![x](fig.png)\n\n![f](fig.png)\n", []string{}},
		{"tall headings", strings.Repeat("## "+long[:600]+"\n\n", 3) + "Uno.\n\n![f](fig.png)\n", []string{}},
		{"after a table", "| a |\n|---|\n| 1 |\n\n![f](fig.png)\n", []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := generateDocxFromSource(t, "# T\n\n"+tc.src, GeneratorOptions{Theme: "professional", AssetRoot: dir, SourceDir: dir})
			if got := keepNextTexts(doc); !slices.Equal(got, tc.want) {
				t.Errorf("kept paragraphs = %q, want %q", got, tc.want)
			}
		})
	}
}

// Encabezado, párrafo, figura y leyenda van en la misma hoja; la leyenda de
// una figura no va con la figura que sigue.
func TestDOCXKeep_FigureWithCaption(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fig.png"), pngOfSize(t, 300, 200), 0o644); err != nil {
		t.Fatal(err)
	}
	image := func(caption string) string {
		return "  IMAGE \"fig.png\" \"Figura\"\n    caption: \"" + caption + "\"\n\n"
	}
	src := "---\nmode: strict\ntitle: \"T\"\n---\n\nSECTION \"Uno\"\n\n  TEXT\n    Antes.\n\n" + image("Primera") + image("Segunda")
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional", AssetRoot: dir, SourceDir: dir})
	if got, want := keepNextTexts(doc), []string{"Antes.", "[img]", "[img]"}; !slices.Equal(got, want) {
		t.Errorf("kept paragraphs = %q, want %q", got, want)
	}
}

// Los topes, en twips, sobre una hoja de 10 pulgadas de alto de texto.
func TestDOCXKeep_Limits(t *testing.T) {
	g := &DOCXGenerator{contentHeightIn: 10}
	heights := func(n, h int) []int { return slices.Repeat([]int{h}, n) }
	for _, tc := range []struct {
		name    string
		heights []int
		head    int
		want    []int
	}{
		{"none", nil, 0, nil},
		{"one", heights(1, 100), 100, nil},
		{"most items", heights(10, 100), 0, seq(0, 8)},
		{"one more item", heights(11, 100), 0, []int{0, 9}},
		{"as tall as it can be", heights(3, 1500), 300, []int{0, 1}},
		{"one twip taller", heights(3, 1500), 301, nil},
		{"one twip taller, enough to split", heights(4, 1200), 1, []int{2}},
		{"tallest pairs", heights(12, 1200), 0, []int{0, 10}},
		{"pairs one twip taller", heights(12, 1201), 0, nil},
	} {
		if got := g.keepTogether(tc.heights, tc.head); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// En una tabla sin encabezado la primera fila también se puede partir, dentro
// de un aviso o en la hoja: si no, LibreOffice perdía las que siguen.
func TestDOCXKeep_TableWithoutHeader(t *testing.T) {
	cells := [][]string{{"a", "b"}, {"c", "d"}, {"e", "f"}}
	block := &ast.SpecialBlockElement{BlockType: "info", Elements: []ast.Element{&ast.TableElement{Rows: cells}}}
	doc := buildDOCXXML(t, &ast.AST{ContentBlocks: []ast.ContentBlock{{Title: "T", Elements: []ast.Element{block, &ast.TableElement{Rows: cells}}}}}, GeneratorOptions{Theme: "professional"})
	tables := docxDataTables(doc)
	if len(tables) != 2 {
		t.Fatalf("want 2 tables, got %d", len(tables))
	}
	for k, name := range []string{"in a callout", "in the page"} {
		for i, row := range docxRowPattern.FindAllString(tables[k].xml, -1) {
			if got, want := strings.Contains(row, "<w:cantSplit>"), i > 0; got != want {
				t.Errorf("%s: row %d: cantSplit = %v, want %v", name, i, got, want)
			}
		}
	}
}

// Una fila sin celdas en la fuente va con la que sigue, como las demás: si se
// cortaba la cadena, LibreOffice no dibujaba las filas siguientes.
func TestDOCXKeep_TableWithEmptyRow(t *testing.T) {
	for _, n := range []int{2, 3} { // la fila que va vacía
		lines := strings.Split(strings.TrimSpace(keepTableSource(5, "")), "\n")
		lines[n+1] = "|"
		doc, _ := generateDocxFromSource(t, "# T\n\nAntes.\n\n"+strings.Join(lines, "\n")+"\n\nDespués.\n", GeneratorOptions{Theme: "professional"})
		tables := docxDataTables(doc)
		if len(tables) != 1 {
			t.Fatalf("want 1 table, got %d", len(tables))
		}
		if got, want := keepNextRows(t, tables[0].xml), seq(1, 4); !slices.Equal(got, want) {
			t.Errorf("row %d empty: rows kept with the next one = %v, want %v", n, got, want)
		}
	}
}

// Las imágenes que no caben una junto a otra suman su alto.
func TestDOCXKeep_StackedImagesAreTall(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "i.png"), pngOfSize(t, 90, 90), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		images int
		want   []int
	}{{1, seq(1, 2)}, {40, nil}} {
		src := "| a | b |\n|---|---|\n| 1 | x |\n| 2 | " + strings.Repeat("![i](i.png) ", tc.images) + "|\n| 3 | x |\n"
		doc, _ := generateDocxFromSource(t, "# T\n\n"+src, GeneratorOptions{Theme: "professional", AssetRoot: dir, SourceDir: dir})
		if got := keepNextRows(t, docxDataTables(doc)[0].xml); !slices.Equal(got, tc.want) {
			t.Errorf("%d images: rows kept with the next one = %v, want %v", tc.images, got, tc.want)
		}
	}
}

// El nombre de archivo es el primer párrafo del bloque de código.
func TestDOCXKeep_ListBeforeCodeWithFilename(t *testing.T) {
	code := &ast.CodeElement{Language: "bash", Content: "ls\npwd", Filename: "correr.sh"}
	list := &ast.PointsElement{ListType: "ordered", Items: []ast.PointItem{{Content: "uno"}, {Content: "corre esto:"}}}
	doc := buildDOCXXML(t, &ast.AST{ContentBlocks: []ast.ContentBlock{{Title: "T", Elements: []ast.Element{list, code}}}}, GeneratorOptions{Theme: "professional"})
	if got, want := keepNextTexts(doc), []string{"uno", "corre esto:", "correr.sh", "ls"}; !slices.Equal(got, want) {
		t.Errorf("kept paragraphs = %q, want %q", got, want)
	}
}
