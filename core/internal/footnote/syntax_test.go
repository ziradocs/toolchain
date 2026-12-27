// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package footnote

import (
	"reflect"
	"strings"
	"testing"
)

func TestDefinition(t *testing.T) {
	for _, c := range []struct {
		in, label, text string
		ok              bool
	}{
		{"[^1]: Nota.", "1", "Nota.", true},
		{"[^1]:Nota.", "1", "Nota.", true},
		{"[^1]:\tNota.", "1", "Nota.", true},
		{"[^Ñandú-2]: x", "Ñandú-2", "x", true},
		{"[^0-9]: conjunto", "0-9", "conjunto", true},
		{"[^1]:", "", "", false},
		{"[^1]: ", "", "", false},
		{"[^]: x", "", "", false},
		{"[^a b]: x", "", "", false},
		{"[^a\u00a0b]: x", "", "", false},
		{"[^a\u200bb]: x", "", "", false},
		{"[^a[b]: x", "", "", false},
		{"[^`a`]: x", "", "", false},
		{"[^1](u): x", "", "", false},
		{"[^1]{.danger}: x", "", "", false},
		{"[1]: x", "", "", false},
		{" [^1]: x", "", "", false},
		{"[^1", "", "", false},
		{"", "", "", false},
	} {
		label, at, ok := Definition(c.in)
		text := ""
		if ok {
			text = c.in[at:]
		}
		if label != c.label || text != c.text || ok != c.ok {
			t.Errorf("Definition(%q) = %q, %q, %v", c.in, label, text, ok)
		}
	}
	if !Opens("[^1]:") || Opens("[^1] x") {
		t.Error("Opens: una definición puede traer su texto en la línea siguiente")
	}
}

func TestParagraphsAndSource(t *testing.T) {
	note := "[^1]: Uno.\n\nDos.\n\n[^2]: tres."
	if got := Paragraphs(note); !reflect.DeepEqual(got, []string{"[^1]: Uno.", "Dos.", "[^2]: tres."}) {
		t.Errorf("Paragraphs = %q", got)
	}
	if got := Source(note); got != "[^1]: Uno.\n\n    Dos.\n\n    [^2]: tres." {
		t.Errorf("Source = %q", got)
	}
	for _, s := range []string{"[^1]: Uno.", "Uno.\n\nDos.", "", "x[^1]: a\n\nb"} {
		if Paragraphs(s) != nil || Source(s) != s {
			t.Errorf("%q no es una nota con varios párrafos", s)
		}
	}
}

// Una etiqueta sin cerrar se deja en el primer carácter que no puede llevar.
func TestLabelStopsEarly(t *testing.T) {
	if _, _, ok := Label("[^"+strings.Repeat("a", 1000)+" b]", 0); ok {
		t.Error("una etiqueta con espacio no es una etiqueta")
	}
}
