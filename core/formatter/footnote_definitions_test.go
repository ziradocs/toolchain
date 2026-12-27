// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"encoding/json"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// fmt escribe cada nota en su párrafo, con la sangría de los que siguen al
// primero, y releer la salida da el mismo documento y la misma salida, en los
// dos dialectos.
func TestFormatDocument_FootnoteDefinitions(t *testing.T) {
	const source = "# Uno\n\nTexto[^1].\n[^1]: Primero.\n\n    Segundo\n    sigue.\n\n    [^2]: tercero.\n[^2]: Otra.\n- a\n[^b]: En la lista.\n  - b\n  [^2]: texto\n- c\n"
	const flex = "# Uno\n\nTexto[^1].\n\n[^1]: Primero.\n\n    Segundo sigue.\n\n    [^2]: tercero.\n\n[^2]: Otra.\n\n- a\n  - b [^2]: texto\n- c\n\n[^b]: En la lista.\n"
	const strict = "---\nmode: strict\n---\n\nSECTION \"Uno\"\n  TEXT\n    Texto[^1].\n  TEXT\n    [^1]: Primero.\n\n        Segundo sigue.\n\n        [^2]: tercero.\n  TEXT\n    [^2]: Otra.\n  POINTS\n    - a\n      - b [^2]: texto\n    - c\n  TEXT\n    [^b]: En la lista.\n"

	parse := func(s string) *ast.AST {
		t.Helper()
		doc, diags := parser.New(util.NewNoop()).ParseDocument(s, "x.doclang")
		for _, d := range diags {
			if d.IsError() {
				t.Fatalf("%s\n%s", d, s)
			}
		}
		return doc
	}
	texts := func(doc *ast.AST) string {
		var out []string
		for _, b := range doc.ContentBlocks {
			for _, el := range b.Elements {
				if e, ok := el.(*ast.TextElement); ok {
					out = append(out, e.Content)
				}
			}
		}
		j, _ := json.Marshal(out)
		return string(j)
	}
	want := texts(parse(source))
	for name, c := range map[string]struct {
		format func(*ast.AST) (string, error)
		out    string
	}{"flex": {FormatDocument, flex}, "strict": {FormatDocumentStrict, strict}} {
		in := source
		for pass := 1; pass <= 2; pass++ {
			got, err := c.format(parse(in))
			if err != nil {
				t.Fatalf("%s, pasada %d: %v", name, pass, err)
			}
			if got != c.out {
				t.Fatalf("%s, pasada %d:\n%s\nquiero:\n%s", name, pass, got, c.out)
			}
			if texts(parse(got)) != want {
				t.Errorf("%s: %s, quiero %s", name, texts(parse(got)), want)
			}
			in = got
		}
	}
}

// Dentro de un bloque `[^x]:` no define una nota: su texto se escribe tal cual.
func TestFormatDocument_FootnoteLineInsideBlock(t *testing.T) {
	const source = "# Uno\n\n:::note A\n[^1]: Uno.\n\nDos.\n:::\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
	got, err := FormatDocument(doc)
	if err != nil || !strings.Contains(got, "[^1]: Uno.\n\nDos.\n") {
		t.Errorf("%v\n%s", err, got)
	}
}
