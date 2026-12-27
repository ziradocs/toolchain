// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"strings"
	"testing"
)

func TestFormulaBrackets(t *testing.T) {
	for in, formula := range map[string]bool{
		`\[ x = \frac{a}{b} \]`:         true,
		`\[\alpha\]`:                    true,
		`\[E=mc^2\]`:                    true,
		`\[ a + b \]`:                   true,
		`\[ a \\[2pt] b \{ = \]`:        true,
		"\\[\n  x = 1 \\\\\n  y\n\\]":   true,
		`\[Nota\]`:                      false,
		`\[x\]`:                         false,
		`\[ \]`:                         false,
		`\[\]`:                          false,
		`\[^1\]`:                        false,
		`\[key=value\]`:                 false,
		`\[foo^="bar"\]`:                false,
		`\[user\_name\]`:                false,
		`\[ opciones \]`:                false,
		`\[texto](u) \alpha`:            false,
		`\[^1] y \[ \alpha`:             false,
		"\\[ x =\n\n\\alpha \\]":        false,
		"\\[ x =\n- \\alpha \\]":        false,
		"\\[ x =\n```\n\\alpha\n```\\]": false,
	} {
		if got := len(newScan(in, Lines).math) > 0; got != formula {
			t.Errorf("%q: fórmula %v", in, got)
		}
	}
	for _, c := range []struct{ in, want string }{
		// En la fórmula sólo se leen los escapes de siempre.
		{`\, \[ x \, \* = 1 \] \, `, `escape \, | escape \* | escape \,`},
		{`\[^1] \[a](u) \[Nota\]`, `escape \[ | escape \[ | escape \[ | escape \]`},
		{"\\[\n  x = 1\n\\] \\%", "break \n   | break \n | escape \\%"},
	} {
		if got := tokens(c.in, Lines); got != c.want {
			t.Errorf("%q\n da %q\nquería %q", c.in, got, c.want)
		}
	}
	d := Read(testDocument(text("[1]: #u")))
	if got := d.Source(`[1] \[ a[1] = \frac{1}{2} \] $$a[1]$$ \[1\]`, Lines); got != `[1](#u) \[ a[1] = \frac{1}{2} \] $$a[1]$$ \[1\]` {
		t.Errorf("ligas en una fórmula: %s", got)
	}
}

func TestUnits(t *testing.T) {
	got := Units([]string{"a\\", "  b", "", " \\[", " x = 1", "\\] c", "d", "\\[Nota", "e\\]"})
	want := []string{"a\\\nb", "", "\\[\nx = 1\n\\] c", "d", "\\[Nota", "e\\]"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("da %q", got)
	}
}

func TestFormulasAreLinear(t *testing.T) {
	const n = 100000
	for _, in := range []string{strings.Repeat(`\[ a`, n), strings.Repeat("\\[ a\n", n), strings.Repeat("\\[ x = 1\n", n) + `\]`, strings.Repeat(`\[a\] `, n)} {
		atMost(t, in[:6], func() { Scan(in, Lines) })
		atMost(t, "líneas "+in[:6], func() { Units(strings.Split(in, "\n")) })
	}
}
