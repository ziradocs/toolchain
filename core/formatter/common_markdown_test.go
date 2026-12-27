// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// markdownCase es un documento, los elementos que da y cómo lo escribe fmt.
type markdownCase struct {
	name, source, outline, flex string
}

func parseMarkdown(t *testing.T, source string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("%s\n%s", d, source)
		}
	}
	return doc
}

// runMarkdownCases comprueba cada caso, y que las dos salidas de fmt, la flex y
// la strict, se releen como el mismo documento y ya no cambian.
func runMarkdownCases(t *testing.T, cases []markdownCase) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := parseMarkdown(t, c.source)
			want := outline(doc)
			if want != c.outline {
				t.Errorf("elementos:\n%s\nquiero:\n%s", want, c.outline)
			}
			flex, err := FormatDocument(doc)
			if err != nil {
				t.Fatal(err)
			}
			if flex != c.flex {
				t.Errorf("fmt:\n%s\nquiero:\n%s", flex, c.flex)
			}
			strict, err := FormatDocumentStrict(doc)
			if err != nil {
				t.Fatal(err)
			}
			for _, out := range []struct {
				text   string
				format func(*ast.AST) (string, error)
			}{{flex, FormatDocument}, {strict, FormatDocumentStrict}} {
				again := parseMarkdown(t, out.text)
				if got := outline(again); got != want {
					t.Errorf("releído:\n%s\nquiero:\n%s\nfmt:\n%s", got, want, out.text)
				}
				if twice, err := out.format(again); err != nil || twice != out.text {
					t.Errorf("la segunda pasada cambia (%v):\n%s\nantes:\n%s", err, twice, out.text)
				}
			}
		})
	}
}

// outline resume los elementos de doc, uno por línea.
func outline(doc *ast.AST) string {
	var out []string
	var points func(items []ast.PointItem) string
	points = func(items []ast.PointItem) string {
		var parts []string
		for _, it := range items {
			s := fmt.Sprintf("%q", it.Content)
			if it.Ordinal != nil {
				s = fmt.Sprintf("%d:%s", *it.Ordinal, s)
			}
			if len(it.SubPoints) > 0 {
				s += points(it.SubPoints)
			}
			parts = append(parts, s)
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	var tasks func(items []ast.ChecklistItem) string
	tasks = func(items []ast.ChecklistItem) string {
		var parts []string
		for _, it := range items {
			s := fmt.Sprintf("%v:%q", it.Checked, it.Content)
			if len(it.SubItems) > 0 {
				s += tasks(it.SubItems)
			}
			parts = append(parts, s)
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	for _, block := range doc.ContentBlocks {
		if title := block.Heading + block.Title; title != "" {
			out = append(out, "# "+title)
		}
		for _, el := range block.Elements {
			switch e := el.(type) {
			case *ast.PointsElement:
				out = append(out, e.ListType+points(e.Items))
			case *ast.ChecklistElement:
				out = append(out, "tasks"+tasks(e.Items))
			case *ast.TextElement:
				out = append(out, fmt.Sprintf("text%d %q", e.Level, e.Content))
			case *ast.QuoteElement:
				out = append(out, fmt.Sprintf("quote %q %q", e.Content, e.Author))
			case *ast.SpecialBlockElement:
				out = append(out, fmt.Sprintf("%s %q +%d", e.BlockType, e.Content, len(e.Elements)))
			default:
				j, _ := json.Marshal(el)
				out = append(out, string(el.GetType())+" "+string(j))
			}
		}
	}
	return strings.Join(out, "\n")
}

// Un item menos sangrado que el primero es su hermano, como en CommonMark.
func TestFormatDocument_LessIndentedItem(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"números", "   1. uno\n2. dos\n   1. tres\n", `ordered[1:"uno" 2:"dos"[1:"tres"]]`, "1. uno\n2. dos\n   1. tres\n"},
		{"viñetas tras una línea en blanco", "  - uno\n\n- dos\n", `unordered["uno" "dos"]`, "- uno\n- dos\n"},
		{"tareas", "   - [ ] uno\n- [x] dos\n", `tasks[false:"uno" true:"dos"]`, "- [ ] uno\n- [x] dos\n"},
		{"tareas tras una línea en blanco", "  - [ ] uno\n\n- [x] dos\n  - [ ] tres\n", `tasks[false:"uno" true:"dos"[false:"tres"]]`, "- [ ] uno\n- [x] dos\n  - [ ] tres\n"},
	})
}

// Dos listas seguidas del mismo tipo se escriben con dos líneas en blanco: con
// una sola, al releerlas serían una lista.
func TestFormatDocument_AdjacentLists(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"números", "1. a\n\n\n1. b\n", "ordered[1:\"a\"]\nordered[1:\"b\"]", "1. a\n\n\n1. b\n"},
		{"viñetas y un separador", "- a\n\n---\n\n- b\n", "unordered[\"a\"]\nunordered[\"b\"]", "- a\n\n\n- b\n"},
		{"tareas", "- [ ] a\n\n\n- [ ] b\n", "tasks[false:\"a\"]\ntasks[false:\"b\"]", "- [ ] a\n\n\n- [ ] b\n"},
		{"otro delimitador", "1. a\n1) b\n", "ordered[1:\"a\"]\nordered[1:\"b\"]", "1. a\n\n1) b\n"},
		{"otro marcador", "1. a\n- b\n", "ordered[1:\"a\"]\nunordered[\"b\"]", "1. a\n\n- b\n"},
		{"una letra después", "1. a\n\n\na. b\n", "ordered[1:\"a\"]\ntext0 \"a. b\"", "1. a\n\n\na. b\n"},
	})
}

// Una lista con y sin casillas conserva el orden y los niveles: cada tramo de
// items que sólo tienen tareas es una lista de tareas. Una tarea que cuelga de
// una viñeta, o al revés, se queda en la lista de viñetas.
func TestFormatDocument_MixedTasks(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"empieza en tarea", "- [ ] a\n- b\n- [x] c\n", "tasks[false:\"a\"]\nunordered[\"b\"]\ntasks[true:\"c\"]", "- [ ] a\n- b\n- [x] c\n"},
		{"empieza en viñeta", "- a\n\n- [ ] b\n- [X] c\n  - [ ] d\n", "unordered[\"a\"]\ntasks[false:\"b\" true:\"c\"[false:\"d\"]]", "- a\n- [ ] b\n- [x] c\n  - [ ] d\n"},
		{"tarea bajo viñeta", "- a\n  - [ ] b\n  - c\n- [x] d\n", "unordered[\"a\"[\"[ ] b\" \"c\"]]\ntasks[true:\"d\"]", "- a\n  - [ ] b\n  - c\n- [x] d\n"},
		{"viñeta y número bajo tarea", "- [ ] a\n  - b\n- [ ] c\n  1. [x] d\n", `unordered["[ ] a"["b"] "[ ] c"[1:"[x] d"]]`, "- [ ] a\n  - b\n- [ ] c\n  1. [x] d\n"},
		{"numerada", "1. [ ] a\n2. b\n", `ordered[1:"[ ] a" 2:"b"]`, "1. [ ] a\n2. b\n"},
		{"sigue en otra línea", "- [ ] a\n  sigue\n- [ ] b\nperezosa\n", `tasks[false:"a sigue" false:"b perezosa"]`, "- [ ] a sigue\n- [ ] b perezosa\n"},
		{"sin espacio", "-[ ] a\n-[x]b\n", `tasks[false:"a" true:"b"]`, "- [ ] a\n- [x] b\n"},
		{"un enlace no es una casilla", "- [x](u)\n- [x][r]\n- [ ]\n", `unordered["[x](u)" "[x][r]" "[ ]"]`, "- [x](u)\n- [x][r]\n- [ ]\n"},
		{"notas", "- [ ] a[^1]\n    [^1]: nota\n- b\n", "tasks[false:\"a[^1]\"]\nunordered[\"b\"]\ntext0 \"[^1]: nota\"", "- [ ] a[^1]\n- b\n\n[^1]: nota\n"},
	})
}

// Con nested-list-types-v1 las tareas se leen y se parten igual.
func TestFormatDocument_MixedTasksWithListTypes(t *testing.T) {
	const front = "---\nschema_version: 2.15.0\nast_capabilities: [nested-list-types-v1]\n---\n\n"
	for source, want := range map[string]string{
		"- [ ] a\n- b\n  1. c\n- [x] d\n": "tasks[false:\"a\"]\nunordered[\"b\"[1:\"c\"]]\ntasks[true:\"d\"]",
		"- a\n- [ ] b\n":                  "unordered[\"a\"]\ntasks[false:\"b\"]",
		" - [ ] a\n- [ ] b\n":             `tasks[false:"a" false:"b"]`,
		"-[ ] a\n- b\n":                   "tasks[false:\"a\"]\nunordered[\"b\"]",
	} {
		doc := parseMarkdown(t, front+source)
		if got := outline(doc); got != want {
			t.Errorf("%q:\n%s\nquiero:\n%s", source, got, want)
		}
		out, err := FormatDocument(doc)
		if err != nil {
			t.Fatal(err)
		}
		if got := outline(parseMarkdown(t, out)); got != want {
			t.Errorf("%q, releído:\n%s\nquiero:\n%s", source, got, want)
		}
	}
}
