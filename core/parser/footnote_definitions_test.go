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
			"1 points a;", "2 text [^1]: Uno.", "3 points b;"}},
		{"pegada a una lista numerada", "1. a\n   sigue\n   [^1]: Uno.\n", []string{
			"1 points a sigue;", "3 text [^1]: Uno."}},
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
