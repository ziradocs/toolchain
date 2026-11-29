// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/transform"
)

// coreWritesVariablesAsText dice si el core con el que se compila escribe una
// fecha sin comillas como la escribió el autor y un float64 entero sin
// exponente (issue #560). Contra un core publicado que todavía no lo hace,
// las pruebas de abajo se saltan. La guarda pregunta lo mismo que las pruebas
// afirman, así que con GOWORK=off no prueba nada: las cubre el job que
// compila contra el core del árbol. Se quita cuando doclang requiera un core
// publicado con el arreglo.
func coreWritesVariablesAsText(t *testing.T) bool {
	vars := parseDocLang(t, "---\nvariables:\n  d: 2026-01-01\n---\n\n# T\n").FrontMatter.BuildVariables()
	fm := &ast.FrontMatterNode{Variables: map[string]interface{}{"n": float64(1000000)}}
	return fmt.Sprintf("%v", vars["d"]) == "2026-01-01" && fmt.Sprintf("%v", fm.BuildVariables()["n"]) == "1000000"
}

// variableTextDOCXCases: cada tipo de valor y cómo lo escribe el DOCX.
var variableTextDOCXCases = []struct{ name, yaml, want, id string }{
	{"n", "1000000", "1000000", "s-n-1000000"},
	{"big", "9007199254740993", "9007199254740993", "s-big-9007199254740993"},
	{"f", "0.00001", "0.00001", "s-f-000001"},
	{"fl", "1000000.0", "1000000", "s-fl-1000000"},
	{"tiny", "0.00000015", "1.5e-7", "s-tiny-15e-7"},
	{"yes", "true", "true", "s-yes-true"},
	{"d", "2026-01-01", "2026-01-01", "s-d-2026-01-01"},
	{"dz", "2026-01-01T10:30:00-05:00", "2026-01-01T10:30:00-05:00", "s-dz-2026-01-01t103000-0500"},
	{"l", "[1000000, 2026-02-03, x]", "[1000000 2026-02-03 x]", "s-l-1000000-2026-02-03-x"},
	{"m", "{a: 1000000, b: 2026-01-01}", "map[a:1000000 b:2026-01-01]", "s-m-mapa1000000-b2026-01-01"},
	{"s", "texto", "texto", "s-s-texto"},
}

func variableTextDOCXSource() string {
	var b strings.Builder
	b.WriteString("---\ntitle: T\nvariables:\n")
	for _, c := range variableTextDOCXCases {
		b.WriteString("  " + c.name + ": " + c.yaml + "\n")
	}
	b.WriteString("---\n\n# T\n")
	for _, c := range variableTextDOCXCases {
		v := "{{" + c.name + "}}"
		b.WriteString("\n# S " + c.name + " " + v + "\n\n")
		for level := 2; level <= 6; level++ {
			fmt.Fprintf(&b, "%s H%d %s %s\n\n", strings.Repeat("#", level), level, c.name, v)
		}
		b.WriteString("P " + c.name + " " + v + ".\n\n[ir " + c.name + "](#" + c.id + ")\n")
	}
	return b.String()
}

func passthroughFilter(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the passthrough filter is a shell script")
	}
	path := filepath.Join(t.TempDir(), "passthru.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestDOCXVariableTextSameWithAndWithoutFilter: el DOCX escribe cada tipo de
// valor igual con --filter que sin filtro, en el título de una sección (y su
// marcador), en los encabezados de nivel 2 a 6 y en un párrafo, y lo mismo
// que el HTML (issue #560). Antes, un entero que pasó por el filtro salía
// 1e+06 y una fecha sin comillas "2026-01-01 00:00:00 +0000 UTC" sin filtro.
func TestDOCXVariableTextSameWithAndWithoutFilter(t *testing.T) {
	if !coreWritesVariablesAsText(t) {
		t.Skip("this core does not write variable values as text yet")
	}
	src := variableTextDOCXSource()
	filtered, err := transform.RunFilters(parseDocLang(t, src), []string{passthroughFilter(t)}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	plainXML := buildDOCXXML(t, parseDocLang(t, src), GeneratorOptions{})
	filteredXML := buildDOCXXML(t, filtered, GeneratorOptions{})
	if plainXML != filteredXML {
		t.Errorf("document.xml differs with the filter:\nwithout %s\nwith    %s", docxVisibleText(plainXML), docxVisibleText(filteredXML))
	}
	for label, xml := range map[string]string{"without filter": plainXML, "with filter": filteredXML} {
		paras := docxStyledTexts(xml)
		headings := docxBookmarkHeadings(xml)
		links := map[string]string{}
		for _, l := range docxLinks(xml) {
			links[l.text] = l.attrs["w:anchor"]
		}
		for _, c := range variableTextDOCXCases {
			want := []string{"Heading1: S " + c.name + " " + c.want, "P " + c.name + " " + c.want + "."}
			for level := 2; level <= 6; level++ {
				// El DOCX escribe los niveles 5 y 6 con el estilo Heading4.
				want = append(want, fmt.Sprintf("Heading%d: H%d %s %s", min(level, 4), level, c.name, c.want))
			}
			for _, w := range want {
				if !hasParagraph(paras, w) {
					t.Errorf("%s: no paragraph %q in %q", label, w, paras)
				}
			}
			// Un vínculo al id de la sección con el valor escrito así llega a
			// su encabezado.
			anchor, ok := links["ir "+c.name]
			if heading := headings[anchor]; !ok || heading != "S "+c.name+" "+c.want {
				t.Errorf("%s: [ir %s](#%s) points to %q (%q), want the heading %q", label, c.name, c.id, anchor, heading, "S "+c.name+" "+c.want)
			}
		}
	}
	ids := renderer.DocumentSectionAnchors(parseDocLang(t, src), true)
	for i, c := range variableTextDOCXCases {
		if ids[i+1] != c.id {
			t.Errorf("id of section {{%s}} = %q, want %q", c.name, ids[i+1], c.id)
		}
	}
}
