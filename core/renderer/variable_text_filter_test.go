// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/transform"
	"go.ziradocs.com/core/v2/util"
)

// variableTextCases son las variables de cada tipo de valor y cómo se
// escribe cada una (issue #560), ya escapado como sale en el HTML.
var variableTextCases = []struct {
	name, yaml, want, id string
}{
	{"n", "1000000", "1000000", "1000000"},
	{"neg", "-42", "-42", "-42"},
	{"big", "9007199254740993", "9007199254740993", "9007199254740993"},
	{"f", "0.00001", "0.00001", "000001"},
	{"dec", "2.5", "2.5", "25"},
	{"fl", "1000000.0", "1000000", "1000000"},
	{"tiny", "0.00000015", "1.5e-7", "15e-7"},
	{"huge", "1.0e+21", "1e+21", "1e21"},
	{"yes", "true", "true", "true"},
	{"no", "false", "false", "false"},
	{"d", "2026-01-01", "2026-01-01", "2026-01-01"},
	{"dz", "2026-01-01T10:30:00-05:00", "2026-01-01T10:30:00-05:00", "2026-01-01t103000-0500"},
	{"dn", "2026-01-01 10:30:00", "2026-01-01T10:30:00Z", "2026-01-01t103000z"},
	{"l", "[1000000, 2.5, 2026-02-03, x]", "[1000000 2.5 2026-02-03 x]", "1000000-25-2026-02-03-x"},
	{"m", "{a: 1000000, b: 2026-01-01}", "map[a:1000000 b:2026-01-01]", "mapa1000000-b2026-01-01"},
	{"s", "texto", "texto", "texto"},
	{"q", `"2026-01-01"`, "2026-01-01", "2026-01-01"},
	{"z", "~", "&lt;nil&gt;", "nil"},
	{"nz", "-0.0", "0", "0"},
	{"dk", "{2026-01-01: x}", "map[2026-01-01:x]", "map2026-01-01x"},
	{"dfrac", "2026-01-01T01:02:03.500+00:00", "2026-01-01T01:02:03.5Z", "2026-01-01t0102035z"},
}

// variableTextSource es un documento con una sección por variable, cada una
// con la variable en su título, en un encabezado de cada nivel 2 a 6 y en un
// párrafo.
func variableTextSource() string {
	var b strings.Builder
	b.WriteString("---\ntitle: T\nvariables:\n")
	for _, c := range variableTextCases {
		b.WriteString("  " + c.name + ": " + c.yaml + "\n")
	}
	b.WriteString("---\n\n# T\n")
	for _, c := range variableTextCases {
		v := "{{" + c.name + "}}"
		b.WriteString("\n# S " + c.name + " " + v + "\n\n")
		for level := 2; level <= 6; level++ {
			b.WriteString(strings.Repeat("#", level) + " H" + string(rune('0'+level)) + " " + c.name + " " + v + "\n\n")
		}
		b.WriteString("P " + c.name + " " + v + ".\n")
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

var nonceAttr = regexp.MustCompile(`nonce(-|=")[A-Za-z0-9+/=]+`)

func variableTextHTML(doc *ast.AST) (string, []string) {
	ctx := renderer.NewDefaultRenderContext()
	ctx.LiteralCode = true
	html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{}, ctx)
	return nonceAttr.ReplaceAllString(html, "nonce"), renderer.DocumentSectionAnchors(doc, true)
}

// TestVariableTextSameWithAndWithoutFilter: cada tipo de valor se escribe
// igual con --filter (ida y vuelta por JSON) que sin filtro, en el título de
// una sección y su id, en los encabezados de nivel 2 a 6 y en un párrafo
// (issue #560). Antes, un entero llegaba del filtro como float64 y salía
// 1e+06, y una fecha sin comillas salía "2026-01-01 00:00:00 +0000 UTC" sin
// filtro y "2026-01-01T00:00:00Z" con filtro.
func TestVariableTextSameWithAndWithoutFilter(t *testing.T) {
	src := variableTextSource()
	plain, diags := parser.New(util.NewNoop()).ParseDocument(src, "vars.md")
	if plain == nil {
		t.Fatalf("parse failed: %v", diags)
	}
	toFilter, _ := parser.New(util.NewNoop()).ParseDocument(src, "vars.md")
	filtered, err := transform.RunFilters(toFilter, []string{passthroughFilter(t)}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	for label, doc := range map[string]*ast.AST{"without filter": plain, "with filter": filtered} {
		html, ids := variableTextHTML(doc)
		for i, c := range variableTextCases {
			if want := "s-" + strings.ToLower(c.name) + "-" + c.id; ids[i+1] != want {
				t.Errorf("%s: id of section {{%s}} = %q, want %q", label, c.name, ids[i+1], want)
			}
			if want := ">S " + c.name + " " + c.want + "<"; !strings.Contains(html, want) {
				t.Errorf("%s: section {{%s}}: no %q in the HTML", label, c.name, want)
			}
			for level := 2; level <= 6; level++ {
				h := "H" + string(rune('0'+level))
				re := regexp.MustCompile(`<h` + string(rune('0'+level)) + `[^>]*>` + regexp.QuoteMeta(h+" "+c.name+" "+c.want) + `</h`)
				if !re.MatchString(html) {
					t.Errorf("%s: %s {{%s}}: no %q in an <h%d>", label, h, c.name, c.want, level)
				}
			}
			if want := "<p>P " + c.name + " " + c.want + ".</p>"; !strings.Contains(html, want) {
				t.Errorf("%s: paragraph {{%s}}: no %q in the HTML", label, c.name, want)
			}
		}
	}

	// El JSON del AST, el que lee el visor, también es el mismo.
	plainJSON, _ := json.Marshal(plain.FrontMatter.Variables)
	filteredJSON, _ := json.Marshal(filtered.FrontMatter.Variables)
	if string(plainJSON) != string(filteredJSON) {
		t.Errorf("frontMatter.variables differs with the filter:\nwithout %s\nwith    %s", plainJSON, filteredJSON)
	}

	plainHTML, plainIDs := variableTextHTML(plain)
	filteredHTML, filteredIDs := variableTextHTML(filtered)
	if !reflect.DeepEqual(plainIDs, filteredIDs) {
		t.Errorf("section ids differ with the filter:\nwithout %v\nwith    %v", plainIDs, filteredIDs)
	}
	if plainHTML != filteredHTML {
		a, b := strings.Split(plainHTML, "\n"), strings.Split(filteredHTML, "\n")
		for i := 0; i < len(a) && i < len(b); i++ {
			if a[i] != b[i] {
				t.Errorf("the HTML differs with the filter, line %d:\nwithout %s\nwith    %s", i+1, a[i], b[i])
				break
			}
		}
		if len(a) != len(b) {
			t.Errorf("the HTML differs with the filter: %d lines, %d with it", len(a), len(b))
		}
	}
}
