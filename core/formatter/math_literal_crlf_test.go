// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// fmt de una fórmula con math-source-v1 en una fuente CRLF da la vuelta: lo
// que escribe se vuelve a leer con el mismo contenido. Con "$$  \r", la
// primera línea de la fórmula quedaba "  \r" (en blanco, con su "\r"); fmt la
// escribía así en el <<math>>, y al releerla, ya como línea en blanco, perdía
// el "\r" (#566).
func TestFormatLiteralMathCRLFRoundTrip(t *testing.T) {
	const doc = "---\r\nast_capabilities:\r\n  - math-source-v1\r\n---\r\n# Action Items\r\n\r\n"
	const pres = "---\r\ntitle: T\r\nmode: strict\r\nast_capabilities:\r\n  - math-source-v1\r\n---\r\n\r\nSLIDE s1\r\n  TITLE \"T\"\r\n"
	for _, tc := range []struct{ name, src, file string }{
		{"opening line with only spaces", doc + "$$  \r\nx = 1\r\n$$\r\n", "d.md"},
		{"text on the opening line", doc + "$$ x = 1\r\ny = 2\r\n$$\r\n", "d.md"},
		{"blank line inside", doc + "$$\r\nx\r\n\r\n  y\r\n$$\r\n", "d.md"},
		{"closing line with text", doc + "$$\r\n  a &= 1 \\\\\r\n\r\n  b &= 2 $$\r\n\r\nTexto.\r\n", "d.md"},
		{"one-line formula", doc + "$$x^2$$\r\n\r\nTexto.\r\n", "d.md"},
		{"angle block", doc + "<<math>>\r\nx\r\n\r\n  y\r\ncaption: C\r\n<<end>>\r\n", "d.md"},
		{"strict presentation", pres + "  <<math>>\r\n    x\r\n\r\n    y\r\n  <<end>>\r\n", "s.slidelang"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parse := func(src string) []string {
				t.Helper()
				p := parser.New(util.NewNoop())
				var d *ast.AST
				if strings.HasSuffix(tc.file, ".slidelang") {
					d, _ = p.Parse(src, tc.file)
				} else {
					d, _ = p.ParseDocument(src, tc.file)
				}
				if d == nil {
					t.Fatalf("parse failed:\n%q", src)
				}
				var out []string
				_ = ast.Walk(d, func(n ast.Node) error {
					if m, ok := n.(*ast.MathElement); ok {
						out = append(out, m.Content)
					}
					return nil
				})
				return out
			}
			format := func(src string) string {
				t.Helper()
				p := parser.New(util.NewNoop())
				var d *ast.AST
				var out string
				var err error
				if strings.HasSuffix(tc.file, ".slidelang") {
					d, _ = p.Parse(src, tc.file)
					out, err = FormatStrict(d)
				} else {
					d, _ = p.ParseDocument(src, tc.file)
					out, err = FormatDocument(d)
				}
				if err != nil {
					t.Fatalf("format: %v", err)
				}
				return out
			}
			want := parse(tc.src)
			if len(want) == 0 {
				t.Fatal("no formula read")
			}
			for _, m := range want {
				for _, line := range strings.Split(m, "\n") {
					if strings.TrimSpace(line) == "" && strings.HasSuffix(line, "\r") {
						t.Errorf("a blank line of the formula keeps its \\r: %q", m)
					}
				}
			}
			out := format(tc.src)
			if got := parse(out); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("after fmt the formulas are %q, want %q\nfmt wrote:\n%q", got, want, out)
			}
			if again := format(out); again != out {
				t.Errorf("fmt is not idempotent:\n%q\nthen\n%q", out, again)
			}
		})
	}
}
