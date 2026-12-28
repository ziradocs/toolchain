// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// outline resume los elementos de un documento: línea, tipo y contenido.
func outline(doc *ast.AST) []string {
	var out []string
	for _, block := range doc.ContentBlocks {
		for _, el := range block.Elements {
			content := ""
			switch e := el.(type) {
			case *ast.TextElement:
				content = e.Content
			case *ast.PointsElement:
				for _, item := range e.Items {
					content += item.Content + ";"
				}
			case *ast.ChecklistElement:
				for _, item := range e.Items {
					content += item.Content + ";"
				}
			case *ast.GridElement:
				var columns []string
				for _, c := range e.Columns {
					texts := []string{c.Content}
					for i, nested := range c.Elements {
						if i == 0 {
							texts = nil
						}
						texts = append(texts, nested.(*ast.TextElement).Content)
					}
					columns = append(columns, strings.Join(texts, ","))
				}
				content = strings.Join(columns, "|")
			case *ast.QuoteElement:
				content = e.Content
			case *ast.SpecialBlockElement:
				content = e.Content
			}
			out = append(out, fmt.Sprintf("%d %s %s", el.GetPosition().Line, el.GetType(), content))
		}
	}
	return out
}

func documentOutline(t *testing.T, source string) []string {
	t.Helper()
	doc, diags := New(util.NewNoop()).ParseDocument(source, "x.doclang")
	assertNoErrors(t, diags)
	return outline(doc)
}

func TestDocumentFootnoteDefinitions(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     []string
	}{
		{"seguidas", "Texto[^1].\n\n[^1]: Uno.\n[^dos]: Dos\nsigue.\n", []string{
			"1 text Texto[^1].", "3 text [^1]: Uno.", "4 text [^dos]: Dos sigue."}},
		{"primera y última línea", "[^1]: Uno.\n\nTexto.\n\n[^2]: Dos.", []string{
			"1 text [^1]: Uno.", "3 text Texto.", "5 text [^2]: Dos."}},
		{"varios párrafos", "[^1]: Uno.\n\n    Dos\n    sigue.\n\n\n    Tres.\n\nCuerpo.\n", []string{
			"1 text [^1]: Uno.\n\nDos sigue.\n\nTres.", "9 text Cuerpo."}},
		{"CRLF", "Texto.\r\n[^1]: Uno.\r\n\r\n    Dos.\r\n[^2]: Otra.\r\n", []string{
			"1 text Texto.", "2 text [^1]: Uno.\n\nDos.", "5 text [^2]: Otra."}},
		{"tabuladores", "[^1]:\tUno.\n\n\tDos.\n", []string{"1 text [^1]:\tUno.\n\nDos."}},
		{"pegada a un párrafo", "Texto.\n   [^1]: Uno.\n", []string{"1 text Texto.", "2 text [^1]: Uno."}},
		{"cuatro espacios siguen el párrafo", "Texto.\n    [^1]: Uno.\n", []string{"1 text Texto. [^1]: Uno."}},
		{"pegada a una lista", "- a\n[^1]: Uno.\n- b\n", []string{
			"1 points a;b;", "2 text [^1]: Uno."}},
		{"pegada a una lista numerada", "1. a\n   sigue\n   [^1]: Uno.\n", []string{
			"1 points a sigue [^1]: Uno.;"}},
		{"pegada a una tabla", "| a |\n|---|\n| b |\n[^1]: Uno.\n", []string{"1 table ", "4 text [^1]: Uno."}},
		{"pegada a una cita", "> a\n[^1]: Uno.\n", []string{"1 quote a", "2 text [^1]: Uno."}},
		{"pegada a un encabezado", "## A\n[^1]: Uno.\n## B\n", []string{
			`1 text <h2 id="a">A</h2>`, "2 text [^1]: Uno.", `3 text <h2 id="b">B</h2>`}},
		{"el texto en la línea siguiente", "[^1]:\nUno.\n[^2]:\n\n    Dos.\n", []string{
			"1 text [^1]: Uno.", "3 text [^2]: Dos."}},
		{"un párrafo de la nota que parece otra nota", "[^1]: Uno.\n\n    [^2]: a.\n\n    b.\n[^2]: Dos.\n", []string{
			"1 text [^1]: Uno.\n\n[^2]: a.\n\nb.", "6 text [^2]: Dos."}},
		{"una lista sangrada queda en el cuerpo", "[^1]: Uno.\n\n    - a\n\n    Sigue.\n", []string{
			"1 text [^1]: Uno.", "3 points a;", "5 text Sigue."}},
		{"código sangrado queda en el cuerpo", "[^1]: Uno.\n\n    ```\n    x\n    ```\n", []string{
			"1 text [^1]: Uno.", "3 code "}},
		{"en un bloque o una cita es texto", ":::note A\nx\n[^1]: Uno.\n:::\n\n> a\n> [^1]: Dos.\n\n- [^1]: Tres.\n", []string{
			"1 special_block x\n[^1]: Uno.", "6 quote a\n[^1]: Dos.", "9 points [^1]: Tres.;"}},
		{"en una columna es texto", "::: grid\n::: column\na\n[^1]: Uno.\n:::\n::: column typed\nb\n[^2]: Dos.\n\n    Tres.\n:::\n:::\n", []string{
			"1 grid a\n[^1]: Uno.|b [^2]: Dos.,Tres."}},
		{"una lista de tareas o código sangrados no son un párrafo", "[^1]: Uno.\n\n    1. a\n\n[^2]: Dos.\n\n    -[ ] b\n", []string{
			"1 text [^1]: Uno.", "3 points a;", "5 text [^2]: Dos.", "7 checklist b;"}},
		{"no son definiciones", "Texto\n[^1](u): a\n[^1]{.danger}: b\n[^a b]: c\n[1]: d\n", []string{
			"1 text Texto [^1](u): a [^1]{.danger}: b [^a b]: c [1]: d"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := documentOutline(t, c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

// listOutline resume las listas de un documento con sus niveles y sus números,
// y los demás textos.
func listOutline(doc *ast.AST) []string {
	var out []string
	var points func(items []ast.PointItem, level string)
	points = func(items []ast.PointItem, level string) {
		for _, item := range items {
			mark := "-"
			if item.Ordinal != nil {
				mark = fmt.Sprintf("%d%s", *item.Ordinal, item.Delimiter)
			}
			out = append(out, level+mark+" "+item.Content)
			points(item.SubPoints, level+"  ")
		}
	}
	var checks func(items []ast.ChecklistItem, level string)
	checks = func(items []ast.ChecklistItem, level string) {
		for _, item := range items {
			out = append(out, level+"[] "+item.Content)
			checks(item.SubItems, level+"  ")
		}
	}
	for _, block := range doc.ContentBlocks {
		for _, el := range block.Elements {
			switch e := el.(type) {
			case *ast.TextElement:
				out = append(out, e.Content)
			case *ast.PointsElement:
				out = append(out, "lista")
				points(e.Items, "  ")
			case *ast.ChecklistElement:
				out = append(out, fmt.Sprintf("tareas %d-%d", e.Position.Line, e.EndPosition.Line))
				checks(e.Items, "  ")
			}
		}
	}
	return out
}

// Una definición junto a una lista no le quita items ni les cambia el nivel o
// el número: sangrada dentro de un item es su texto, y pegada a la lista sale
// después de ella.
func TestDocumentFootnoteDefinitionsNextToLists(t *testing.T) {
	const typed = "---\nast_capabilities: [nested-list-types-v1]\n---\n\n"
	for _, c := range []struct {
		name, in string
		want     []string
	}{
		{"dentro de un paso", "1. Uno[^1].\n   [^1]: Nota.\n2. Dos.\n3. Tres.\n", []string{
			"lista", "  1. Uno[^1]. [^1]: Nota.", "  2. Dos.", "  3. Tres."}},
		{"pegada a los pasos", "1. Uno[^1].\n[^1]: Nota.\n[^2]: Otra\nsigue.\n2. Dos.\n3. Tres.\n", []string{
			"lista", "  1. Uno[^1].", "  2. Dos.", "  3. Tres.", "[^1]: Nota.", "[^2]: Otra sigue."}},
		{"dentro de una viñeta con sublista", "- a[^1]\n  [^1]: nota\n  - b\n- c\n", []string{
			"lista", "  - a[^1] [^1]: nota", "    - b", "  - c"}},
		{"dentro de la viñeta de afuera", "- a\n  - b[^1]\n  [^1]: nota\n- c\n", []string{
			"lista", "  - a", "    - b[^1] [^1]: nota", "  - c"}},
		{"pegada antes de una sublista", "- a[^1]\n[^1]: nota\n\n    Dos.\n  - b\n\n- c\n", []string{
			"lista", "  - a[^1]", "    - b", "  - c", "[^1]: nota\n\nDos."}},
		{"menos sangrada que el texto del paso", "10. a[^1]\n   [^1]: nota\n11. b\n", []string{
			"lista", "  10. a[^1]", "  11. b", "[^1]: nota"}},
		{"un número que es texto", "- a[^1]\n[^1]: nota de\n  1998. sigue\n- b\n", []string{
			"lista", "  - a[^1]", "  - b", "[^1]: nota de 1998. sigue"}},
		{"después cambia el tipo de lista", "- a[^1]\n[^1]: nota\n2. b\n", []string{
			"lista", "  - a[^1]", "[^1]: nota", "lista", "  2. b"}},
		{"la lista termina en la nota", "1. a[^1]\n[^1]: nota\n\nTexto.\n", []string{
			"lista", "  1. a[^1]", "[^1]: nota", "Texto."}},
		{"tareas", "- [ ] a[^1]\n[^1]: nota\n  - [x] b\n  [^2]: otra\n- [ ] c\n[^3]: fin\n", []string{
			"tareas 1-5", "  [] a[^1]", "    [] b", "  [] c", "[^1]: nota", "[^2]: otra", "[^3]: fin"}},
		{"tareas y luego pasos", "- [ ] a[^1]\n[^1]: nota\n2. b\n", []string{
			"tareas 1-1", "  [] a[^1]", "[^1]: nota", "lista", "  2. b"}},
		{"una tarea más afuera que la primera", "  - [ ] a[^1]\n[^1]: nota\n- [x] b\n", []string{
			"tareas 1-1", "  [] a[^1]", "[^1]: nota", "tareas 3-3", "  [] b"}},
		{"listas con tipo", typed + "1. a[^1]\n[^1]: nota\n   - b\n   [^2]: otra\n2. c\n", []string{
			"lista", "  1. a[^1]", "    - b", "  2. c", "[^1]: nota", "[^2]: otra"}},
		{"en una sublista de tareas", "- [ ] a\n  - [ ] b[^1]\n    [^1]: nota\n    [^2]: otra\n      sigue\n  - [ ] c\n- [ ] d\n", []string{
			"tareas 1-7", "  [] a", "    [] b[^1]", "    [] c", "  [] d", "[^1]: nota", "[^2]: otra sigue"}},
		{"en una sublista con tipo", typed + "1. a\n   1. b[^1]\n      [^1]: nota\n   2. c\n2. d\n", []string{
			"lista", "  1. a", "    1. b[^1]", "    2. c", "  2. d", "[^1]: nota"}},
		{"en una sublista de pasos es texto", "- a\n  - b[^1]\n    [^1]: nota\n  - c\n- d\n", []string{
			"lista", "  - a", "    - b[^1] [^1]: nota", "    - c", "  - d"}},
		{"más sangrada que la nota de arriba sigue su texto", "- [ ] a[^1]\n[^1]: nota\n    [^2]: texto\n- [ ] b\n", []string{
			"tareas 1-4", "  [] a[^1]", "  [] b", "[^1]: nota [^2]: texto"}},
		{"sin lista un número no corta la nota", "Texto[^1].\n[^1]: nota de\n1998. sigue\n", []string{
			"Texto[^1].", "[^1]: nota de 1998. sigue"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc, diags := New(util.NewNoop()).ParseDocument(c.in, "x.doclang")
			assertNoErrors(t, diags)
			if got := listOutline(doc); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

func TestDocumentStrictFootnoteDefinitions(t *testing.T) {
	const head = "SECTION \"S\"\n  TEXT\n"
	for _, c := range []struct {
		name, in string
		want     []string
	}{
		{"cada línea abre su nota", head + "    Texto\n    sigue.\n    [^1]: Uno\n    sigue.\n    [^b]: Dos.\n", []string{
			"2 text Texto sigue.", "5 text [^1]: Uno sigue.", "7 text [^b]: Dos."}},
		{"varios párrafos", head + "    [^1]: Uno.\n\n        Dos\n        sigue.\n\n    Texto.\n", []string{
			"2 text [^1]: Uno.\n\nDos sigue.", "8 text Texto."}},
		{"cuatro espacios sin línea en blanco siguen el párrafo", head + "    Texto.\n        [^1]: Uno.\n", []string{
			"2 text Texto. [^1]: Uno."}},
		{"en la línea del TEXT", "SECTION \"S\"\n  TEXT [^1]: Uno.\n    [^2]: Dos.\n", []string{
			"2 text [^1]: Uno.", "3 text [^2]: Dos."}},
		{"el texto en la línea siguiente", head + "    [^1]:\n\n        Uno.\n", []string{"2 text [^1]: Uno."}},
		{"el primer párrafo termina como una definición", head + "    [^1]: Uno [^b]:\n\n        Dos.\n", []string{
			"2 text [^1]: Uno [^b]:\n\nDos."}},
		{"sin definiciones las líneas en blanco no separan", head + "    Texto[^1].\n\n    Sigue.\n", []string{
			"2 text Texto[^1]. Sigue."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc, diags := parseStrictDoc(t, c.in)
			assertNoErrors(t, diags)
			if got := outline(doc); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}

	_, diags := parseStrictDoc(t, head+"    Texto.\n  [^1]: Fuera de TEXT.\n")
	assertOneErrorContaining(t, diags, "[^1]")
}

// En una presentación `[^x]: texto` es texto, en los dos dialectos: el corte
// es solo de los parsers de documentos.
func TestSlidesKeepFootnoteLinesAsText(t *testing.T) {
	const notes = "Texto[^1].\n[^1]: Uno.\n[^2]: Dos.\n\n    Tres.\n"
	doc, _ := NewFlexParser("# A\n\n"+notes+"\n- a\n[^3]: b\n", util.NewNoop()).Parse()
	want := []string{"3 text Texto[^1]. [^1]: Uno. [^2]: Dos.", "7 text Tres.", "9 points a [^3]: b;"}
	if got := outline(doc); !reflect.DeepEqual(got, want) {
		t.Errorf("flex: %q", got)
	}
	doc, _ = NewStrictParser("SLIDE\n  TEXT\n    Texto[^1].\n    [^1]: Uno.\n\n        Dos.\n", util.NewNoop()).Parse()
	want = []string{"2 text Texto[^1]. [^1]: Uno. Dos."}
	if got := outline(doc); !reflect.DeepEqual(got, want) {
		t.Errorf("strict: %q", got)
	}
}

// Miles de definiciones, con y sin párrafos sangrados, cuestan lo mismo por
// línea: 4 veces más texto no puede costar 16 veces más.
func TestDocumentFootnoteDefinitionsLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("mide tiempo")
	}
	for name, unit := range map[string]string{
		"seguidas":     "[^%d]: Nota.\n",
		"con párrafos": "[^%d]: Nota.\n\n    [^1]: Dos.\n\n    Tres.\n",
		"solas":        "[^%d]:\n\n",
		"una nota":     "    [^%d]: Otro párrafo.\n\n",
		"en una lista": "%d. Paso.\n[^a]: Nota.\n[^b]: Otra.\n",
	} {
		run := func(n int) time.Duration {
			var b strings.Builder
			b.WriteString("[^0]: Uno.\n\n")
			for i := 1; i <= n; i++ {
				fmt.Fprintf(&b, unit, i)
			}
			best := time.Hour
			for range 3 {
				start := time.Now()
				NewDocumentFlexParser(b.String(), util.NewNoop()).Parse()
				best = min(best, time.Since(start))
			}
			return best
		}
		small, large := run(1500), run(6000)
		if large > 10*small && large > 200*time.Millisecond {
			t.Errorf("%s: %v con 1500 y %v con 6000", name, small, large)
		}
	}
}
