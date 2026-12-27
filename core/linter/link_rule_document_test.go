// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// LINK001 lee las ligas de un documento como el HTML: las de un comentario o
// con un escape no lo son, y las que van por referencia sí.
func TestLinkDestinationRuleReadsDocumentMarkdown(t *testing.T) {
	for source, want := range map[string]int{
		"Ver [a](javascript:x).":                           1,
		"Ver [a][1] y ![b][1].\n\n[1]: javascript:x":       2,
		"# T [a][1]\n\nx\n\n[1]: javascript:x":             1,
		"[1]: javascript:x":                                0,
		"a <!-- [a](javascript:x) --> \\[a](javascript:x)": 0,
		"<javascript:x> https://a.mx/javascript:x":         0,
	} {
		doc, _ := parser.New(util.NewNoop()).ParseDocument(source+"\n", "x.doclang")
		n := 0
		for _, d := range New().WithDialect(DialectDocuments).Lint(doc) {
			if d.RuleID == "LINK001" {
				n++
			}
		}
		if n != want {
			t.Errorf("%q da %d avisos, quería %d", source, n, want)
		}
	}
}
