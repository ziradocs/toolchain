// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// TestFormatDocument_VariablesIdempotent: `fmt` de una fuente con -0.0 y con
// una fecha sin comillas en `variables:` llega a su forma fija en la primera
// pasada (issue #560). Antes escribía `nz: -0` y en la segunda pasada `nz: 0`.
func TestFormatDocument_VariablesIdempotent(t *testing.T) {
	format := func(src string) string {
		t.Helper()
		doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
		if doc == nil {
			t.Fatalf("parse: %v", diags)
		}
		out, err := FormatDocument(doc)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	src := "---\ntitle: T\nvariables:\n  nz: -0.0\n  l: [-0.0, 1]\n  d: 2026-01-01\n  n: 1000000\n---\n\n# T\n\nTexto {{nz}}.\n"
	first := format(src)
	if second := format(first); second != first {
		t.Errorf("fmt is not idempotent:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
	for _, want := range []string{"nz: 0\n", "- 0\n", `d: "2026-01-01"`, "1000000\n"} {
		if !strings.Contains(first, want) {
			t.Errorf("fmt output has no %q:\n%s", want, first)
		}
	}
}
