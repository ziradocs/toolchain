// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/linter"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

const footnoteProblems = `# Uno

A[^1] b[^9] c[^2] ` + "`[^8]`" + `.

![alt [^1]](a.png)

> [^3]: cita

[^1]: Uno, ver [^2].

    - lista

[^1]: Otra.
[^2]: Dos.
    | a |
    |---|
    | b |

[^4]: Sin uso.
`

func TestFootnoteRule(t *testing.T) {
	ids := func(diags []diagnostics.Diagnostic) []string {
		var out []string
		for _, d := range diags {
			if len(d.RuleID) > 8 && d.RuleID[:8] == "FOOTNOTE" {
				if d.Severity != diagnostics.Warning {
					t.Errorf("%s no es un aviso", d.RuleID)
				}
				out = append(out, fmt.Sprintf("%d %s", d.Position.Line, d.RuleID))
			}
		}
		slices.Sort(out)
		return out
	}
	doc, diags := parser.New(util.NewNoop()).ParseDocument(footnoteProblems, "x.doclang")
	got := ids(append(diags, linter.New().WithDialect(linter.DialectDocuments).Lint(doc)...))
	want := []string{"11 FOOTNOTE007", "13 FOOTNOTE003", "15 FOOTNOTE007", "19 FOOTNOTE002", "3 FOOTNOTE001", "5 FOOTNOTE005", "7 FOOTNOTE006", "9 FOOTNOTE004"}
	if !slices.Equal(got, want) {
		t.Errorf("avisos:\n%q\nse esperaban\n%q", got, want)
	}

	// Un item sangrado bajo una nota pegada a su lista sigue la lista.
	for _, blank := range []string{"", "\n"} {
		if _, diags := parser.New(util.NewNoop()).ParseDocument("- a[^1]\n[^1]: Uno.\n"+blank+"    - b\n", "x.doclang"); slices.Contains(ids(diags), "3 FOOTNOTE007") || slices.Contains(ids(diags), "4 FOOTNOTE007") {
			t.Errorf("avisó %q", ids(diags))
		}
	}

	// Los campos de texto plano no llevan notas: la definición se queda.
	for _, field := range []string{
		"> cita\n> — Ana[^1], *Libro*\n",
		"<<video src=\"a.mp4\" caption=\"Video[^1]\">>\n",
		"<<math>>\nx\ncaption: \"Pie[^1]\"\n<<end>>\n",
		"<<quiz>>\nquestion: \"¿Qué[^1]?\"\noptions: [\"A\", \"B\"]\nanswer: 0\n<<end>>\n",
	} {
		doc, _ := parser.New(util.NewNoop()).ParseDocument(field+"\n[^1]: Uno.\n", "x.doclang")
		got := ids(linter.New().WithDialect(linter.DialectDocuments).Lint(doc))
		if len(got) != 2 || !strings.Contains(got[0]+got[1], "FOOTNOTE005") {
			t.Errorf("%q avisó %q", field, got)
		}
	}

	deck, diags := parser.New(util.NewNoop()).Parse("---\nmode: flex\n---\n\n"+footnoteProblems, "x.slidelang")
	if deck == nil {
		t.Fatal(diags)
	}
	if got := ids(append(diags, linter.New().Lint(deck)...)); len(got) > 0 {
		t.Errorf("SlideLang avisó %q", got)
	}
	regex, _ := parser.New(util.NewNoop()).ParseDocument("Un patrón [^abc] y [^0-9]+.\n", "x.doclang")
	if got := ids(linter.New().WithDialect(linter.DialectDocuments).Lint(regex)); len(got) > 0 {
		t.Errorf("un patrón avisó %q", got)
	}
}
