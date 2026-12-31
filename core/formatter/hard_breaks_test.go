// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// Cinco vueltas fuente → AST → fuente: el texto de cada párrafo y de cada punto
// vuelve igual, no crece, y la capability se conserva.
func TestHardBreaksRoundTrip(t *testing.T) {
	texts := []string{
		"uno<br>dos", "<br>uno", "uno<br>", "<br>", "<br><br/>uno<BR />dos",
		"**a<br>b** `c<br>d` [e<br>f](g<br>h)", `a\<br>b`, `a\\<br>b`, `a\\\<br>b\`,
		"a<br>- b", "a<br>1. b", "a<br># b", "a<br>@notes: b", "a<br>TEXT", "a <br> b", "<br>- b", "<br># b",
	}
	contents := func(doc *ast.AST) (out []string) {
		_ = ast.Walk(doc, func(n ast.Node) error {
			switch e := n.(type) {
			case *ast.TextElement:
				out = append(out, e.Content)
			case *ast.PointItem:
				out = append(out, e.Content)
			}
			return nil
		})
		return out
	}
	for _, mode := range []string{"strict", "flex", "flex-full", "auto"} {
		var body strings.Builder
		var want []string
		if mode == "strict" {
			body.WriteString("SLIDE content\n  title: \"T\"\n")
		} else {
			body.WriteString("# T\n")
		}
		for _, s := range texts {
			if mode == "strict" {
				body.WriteString("  TEXT\n    " + s + "\n  POINTS\n    3. " + s + "\n      - " + s + "\n        1. " + s + "\n")
			} else {
				body.WriteString("\n" + s + "\n\n3. " + s + "\n   - " + s + "\n     1. " + s + "\n")
			}
			want = append(want, s, s, s, s)
		}
		src := "---\nmode: " + mode + "\nast_capabilities: [hard-breaks-v1, list-start-v1, nested-list-types-v1]\n---\n" + body.String()
		for cycle := 0; cycle < 5; cycle++ {
			doc, diags := parser.New(util.NewNoop()).Parse(src, "f.slidelang")
			for _, d := range diags {
				if d.IsError() {
					t.Fatalf("%s vuelta %d: %s", mode, cycle, d.Message)
				}
			}
			if got := contents(doc); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s vuelta %d:\n got %q\nwant %q", mode, cycle, got, want)
			}
			if !ast.UsesHardBreaks(doc) {
				t.Fatalf("%s vuelta %d: perdió la capability", mode, cycle)
			}
			out, err := FormatStrict(doc)
			if err != nil {
				t.Fatal(err)
			}
			if cycle > 0 && out != src {
				t.Fatalf("%s vuelta %d: fmt no es idempotente", mode, cycle)
			}
			src = out
		}
	}
}
