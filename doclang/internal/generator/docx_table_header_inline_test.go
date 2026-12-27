// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// docxHeaderRow es el XML de la primera fila de la primera tabla de datos.
func docxHeaderRow(t *testing.T, src string, opts GeneratorOptions) string {
	t.Helper()
	doc, _ := generateDocxFromSource(t, src, opts)
	tables := docxDataTables(doc)
	if len(tables) == 0 {
		t.Fatal("no data table")
	}
	return docxRowPattern.FindString(tables[0].xml)
}

// El encabezado de una tabla lleva Markdown en línea, como el <th> del HTML:
// salía "**Planta**", "`id`" y "[Guía](https://…)" con las marcas.
func TestDOCXTableHeader_InlineMarkdown(t *testing.T) {
	src := "# T\n\n| **Planta** | *Estado* y `id` | [Guía](https://example.com/a) | 2 \\* 3 | [Ctrl]{.kbd} |\n" +
		"|---|---|---|---|---|\n| a | b | c | d | e |\n"
	row := docxHeaderRow(t, src, GeneratorOptions{Theme: "professional"})
	text := ""
	for _, m := range regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`).FindAllStringSubmatch(row, -1) {
		text += m[1] + "|"
	}
	if want := "Planta|Estado| y |id|Guía|2 * 3|Ctrl|"; text != want {
		t.Errorf("header text = %q, want %q", text, want)
	}
	runs := docxRunPattern.FindAllString(row, -1)
	if len(runs) != 7 {
		t.Fatalf("want 7 header runs, got %d:\n%s", len(runs), row)
	}
	color := regexp.MustCompile(`<w:color w:val="([0-9A-Fa-f]{6})"`)
	first := color.FindStringSubmatch(runs[0])
	for _, r := range runs {
		// Toda en negrita y con el color del encabezado, también el enlace y
		// el código: los suyos son para el fondo de la página.
		if !strings.Contains(r, "<w:b>") && !strings.Contains(r, "<w:b/>") && !strings.Contains(r, `<w:b `) {
			t.Errorf("header run is not bold: %s", r)
		}
		if c := color.FindStringSubmatch(r); c == nil || first == nil || c[1] != first[1] {
			t.Errorf("header run color = %v, want %v: %s", c, first, r)
		}
	}
	for text, mark := range map[string]string{"Estado": "<w:i", "id": "Consolas", "Guía": "<w:u ", "Ctrl": "Consolas"} {
		found := docxRunsContaining(row, text)
		if len(found) == 0 || !strings.Contains(found[0], mark) {
			t.Errorf("header run %q lost its own style %s: %v", text, mark, found)
		}
	}
}

// Las marcas no cuentan para el ancho: un encabezado en negrita reparte las
// columnas igual que el mismo sin marcas.
func TestDOCXTableHeader_MarksDoNotWiden(t *testing.T) {
	rows := [][]string{{"A-1", "Lunes", "Riego de las macetas del patio"}}
	plain := &ast.TableElement{Headers: []string{"ID", "Turno", "Tarea"}, Rows: rows}
	marked := &ast.TableElement{Headers: []string{"**ID**", "**Turno**", "[Tarea](https://example.com/una/ruta/larga)"}, Rows: rows}
	a, b := docxTableColumnWidths(plain, 3, 9026, 22), docxTableColumnWidths(marked, 3, 9026, 22)
	if !slicesEqual(a, b) {
		t.Errorf("marked header widths = %v, plain = %v", b, a)
	}
}

// Con autoajuste, LibreOffice respeta el ancho escrito: si las palabras de
// todas las columnas caben, ninguna puede quedar en una columna más angosta.
func TestDOCXTableColumns_WholeWordsInAutofit(t *testing.T) {
	src := "# T\n\n| **ID** | **Planta y maceta** | **Cuidado** | **Temporada** | **Herramienta** | **Avance** |\n|---|---|---|---|---|---|\n" +
		"| P-1 | Lavanda y Bugambilias | Fertilización de la tierra cada mes en el patio | Lluvias | Pulverizador con agua tibia y tijeras de mano | Recolectadas: las flores van en frascos de vidrio |\n"
	doc, _ := generateDocxFromSource(t, src, GeneratorOptions{Theme: "professional"})
	table := docxDataTables(doc)[0]
	if table.fixed {
		t.Fatal("the table went fixed; its words fit")
	}
	meter := docxTextMeter{bodyEm: 210, codeEm: 190, codeMono: docxConsolasEm}
	for j, word := range []string{"Bugambilias", "Fertilización", "Temporada", "Pulverizador", "Recolectadas:"} {
		kind := docxTextPlain
		if word == "Temporada" {
			kind = docxTextBold
		}
		w := 0.0
		for _, r := range word {
			w += meter.advance(r, kind)
		}
		if need := int(w) + docxCellTextPadTwips; table.grid[j+1] < need {
			t.Errorf("column %d = %d twips, %q needs %d (%v)", j+1, table.grid[j+1], word, need, table.grid)
		}
	}
	if got, want := sumInts(table.grid), table.tblW; got != want {
		t.Errorf("grid sum = %d, want %d", got, want)
	}
}

// Una tabla donde ya cabía todo conserva su reparto.
func TestDOCXTableColumns_FittingTableKeepsWidths(t *testing.T) {
	elem := &ast.TableElement{Headers: []string{"Nombre", "Nota"}, Rows: [][]string{{"Ana", "Una nota corta"}}}
	widths := docxTableColumnWidths(elem, 2, 9026, 22)
	if got := (docxTextMeter{bodyEm: 220, codeEm: 200}).wholeWordWidths(elem, 2, 9026, widths); !slicesEqual(got, widths) {
		t.Errorf("widths = %v, want them unchanged %v", got, widths)
	}
}

// Lo que el DOCX no reconoce como Markdown sale tal cual y así se mide: sin
// esas marcas, "__init__" se medía como "init" y su columna quedaba corta.
func TestDOCXTableHeader_LiteralCharactersCount(t *testing.T) {
	for header, want := range map[string]string{
		"__init__": "__init__", "Costo [USD]": "Costo [USD]", "foo[0]": "foo[0]", "2**3": "2**3", "a * b": "a * b",
		"**sin cerrar": "**sin cerrar", "!importante": "!importante", "2 \\* 3": "2 * 3",
		"**Monto** [MXN]": "Monto [MXN]", "**Costo [USD]**": "Costo [USD]", "**`id` __init__**": "id __init__", "[Guía](https://example.com/a) `id`": "Guía id", "": "",
		"[**id** __init__](https://example.com/a)": "id __init__", "![**Logo**](a.png)": " ",
	} {
		if got := docxHeaderText(header); got != want {
			t.Errorf("docxHeaderText(%q) = %q, want %q", header, got, want)
		}
	}
}

// El reparto nuevo nunca parte más palabras que el que había, contando la
// fuente del tema y una sustituta más ancha.
func TestDOCXTableColumns_NeverMoreBrokenWords(t *testing.T) {
	elem := &ast.TableElement{
		Headers: []string{"Responsabilidad", "Administración", "Internacionalización", "Estatus"},
		Rows: [][]string{
			{"Contabilidad", "Departamento de Administración y Finanzas", "Pendiente de internacionalización", "Pendiente"},
			{"Infraestructura", "Subdirección de Telecomunicaciones", "Configuración regional", "Autorizado"},
		},
	}
	meter := docxTextMeter{bodyEm: 240, codeEm: 200}
	wide := meter
	wide.substitute = true
	for available := 6000; available <= 10000; available += 250 {
		before := docxTableColumnWidths(elem, 4, available, 24)
		after := meter.wholeWordWidths(elem, 4, available, before)
		if sumInts(after) != available {
			t.Errorf("available %d: sum = %d", available, sumInts(after))
		}
		broken := func(ws []int) int {
			n := 0
			for _, m := range []docxTextMeter{meter, wide} {
				m.protectedNeeds(elem, 4, available, func(j, need int) {
					if ws[j] < need-(docxCellPaddingTwips-docxCellTextPadTwips) {
						n++
					}
				})
			}
			return n
		}
		if broken(after) > broken(before) {
			t.Errorf("available %d: %v breaks more words than %v", available, after, before)
		}
	}
}

// Un code span dentro del destino o del título de un enlace no es texto del
// enlace: no se escribe ni cuenta para el ancho. Sin descartarlo, medir el
// encabezado se salía del texto.
func TestDOCXTableHeader_CodeInsideLinkTarget(t *testing.T) {
	for _, link := range []string{"[Guía](https://example.com/`b`)", "[Guía](https://example.com/a \"`b` c\")"} {
		src := "# T\n\n" + link + "\n\n| " + link + " | Otra |\n|---|---|\n| a | b |\n"
		row := docxHeaderRow(t, src, GeneratorOptions{Theme: "professional"})
		text := ""
		for _, m := range regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`).FindAllStringSubmatch(row, -1) {
			text += m[1] + "|"
		}
		if want := "Guía|Otra|"; text != want {
			t.Errorf("%s: header text = %q, want %q", link, text, want)
		}
	}
}
