// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"testing"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/footnotes"
)

// Aunque una marca se pudiera falsificar, una inválida no esconde las que
// siguen y ninguna se dibuja dentro de una etiqueta o de código.
func TestDocumentNotesForgedMarks(t *testing.T) {
	note := &footnotes.Note{Number: 1, Label: "a"}
	for in, want := range map[string]string{
		"<p>(x (9) (1 (01x) (1)</p>(0)":          `<p>(x (9) (1 (01x) <sup><a id="fnref:1" href="#fn:1" role="doc-noteref">1</a></sup></p>[S]`,
		`<a href="u(0)">x</a><img alt="(1)">(0)`: `<a href="u">x</a><img alt="[^a]">[S]`,
		"<code>(0)(1)</code>(0)":                 "<code>[^a]</code>[S]",
		"(99999999999999999999999)(0)":           "(99999999999999999999999)[S]",
		`<a href="u">x(1)</a>`:                   `<a href="u">x<sup id="fnref:1">1</sup></a>`,
	} {
		n := &documentNotes{open: "(", close: ")", refs: []footnotes.Reference{{}, {Label: "a", Note: note}}, drawn: make([]int, 2)}
		if got := n.resolve(in, func() string { return "[S]" }); got != want {
			t.Errorf("%s\n da %s\nse esperaba %s", in, got, want)
		}
	}
	n := &documentNotes{open: "(", close: ")", refs: make([]footnotes.Reference, 2)}
	if got := n.strip("a (x b (1), (0)"); got != "a (x b," {
		t.Errorf("strip dejó %q", got)
	}
}

func TestRandomMarks(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		open, close := randomMarks()
		for _, mark := range []string{open, close} {
			r, size := utf8.DecodeRuneInString(mark)
			private := r >= 0xF0000 && r <= 0xFFFFD || r >= 0x100000 && r <= 0x10FFFD
			if size != len(mark) || !private {
				t.Fatalf("%+q no es de uso privado", mark)
			}
			seen[mark] = true
		}
		if open == close {
			t.Fatalf("las dos marcas son %+q", open)
		}
	}
	if len(seen) < 3000 {
		t.Errorf("sólo %d marcas distintas", len(seen))
	}
}
