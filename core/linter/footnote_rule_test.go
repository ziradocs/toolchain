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

	// Bajo una nota pegada a una lista: un item que la sigue no avisa, y un
	// bloque que se queda fuera, sí. También entre dos notas pegadas.
	const typed = "---\nast_capabilities: [nested-list-types-v1]\n---\n"
	for source, want := range map[string][]string{
		"- a[^1]\n[^1]: Uno.\n    - b\n":                                                nil,
		"- a[^1]\n[^1]: Uno.\n\n    - b\n":                                              nil,
		"- [ ] a[^1]\n[^1]: Uno.\n\n    - [ ] b\n":                                      nil,
		"- [ ] a[^1]\n    [^1]: Uno.\n    [^2]: Dos.\n    - [ ] b[^2]\n":                nil,
		typed + "- a[^1]\n[^1]: Uno.\n\n    1. b\n":                                     nil,
		"- [ ] a[^1]\n[^1]: Uno.\n    - x\n":                                            {"3 FOOTNOTE007"},
		"- [ ] a[^1]\n[^1]: Uno.\n\n    - x\n":                                          {"4 FOOTNOTE007"},
		"- a[^1]\n[^1]: Uno.\n    | a |\n    |---|\n    | b |\n":                        {"3 FOOTNOTE007"},
		"- [ ] a[^1]\n[^1]: Uno.\n    | a |\n    |---|\n    | b |\n":                    {"3 FOOTNOTE007"},
		typed + "- a[^1]\n[^1]: Uno.\n    | a |\n    |---|\n    | b |\n":                {"6 FOOTNOTE007"},
		"- a[^1]\n[^1]: Uno.\n- b[^2]\n[^2]: Dos.\n\n    | a |\n    |---|\n    | b |\n": {"6 FOOTNOTE007"},
	} {
		doc, diags := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
		if got := ids(append(diags, linter.New().WithDialect(linter.DialectDocuments).Lint(doc)...)); !slices.Equal(got, want) {
			t.Errorf("%q avisó %q, se esperaba %q", source, got, want)
		}
	}

	inItem, _ := parser.New(util.NewNoop()).ParseDocument("1. A[^1]\n   [^1]: nota\n", "x.doclang")
	diags = linter.New().WithDialect(linter.DialectDocuments).Lint(inItem)
	if got := ids(diags); !slices.Equal(got, []string{"1 FOOTNOTE006"}) || !slices.ContainsFunc(diags, func(d diagnostics.Diagnostic) bool {
		return strings.Contains(d.Message, "inside a list item") && strings.Contains(d.Message, "move the definition out of it")
	}) {
		t.Errorf("definida dentro de un elemento avisó %v", diags)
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
