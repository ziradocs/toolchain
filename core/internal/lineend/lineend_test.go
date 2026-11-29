// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package lineend

import (
	"strings"
	"testing"
)

func TestToLF(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"a\nb\n", "a\nb\n"},
		{"a\r\nb\r\n", "a\nb\n"},
		{"a\r\nb\nc\r\n", "a\nb\nc\n"},
		{"a\r\nb", "a\nb"},
		{"\r\n\r\n", "\n\n"},
		{"  \r\n", "  \n"},
		// Un "\r" en medio de una línea no es final de línea.
		{"a\rb\rc", "a\rb\rc"},
		{"a\rb\r\nc", "a\rb\nc"},
		// La racha de "\r" del final del archivo es su final de línea.
		{"a\nb\r", "a\nb"},
		{"a\r\nb\r", "a\nb"},
		{"a\nb\r\r", "a\nb"},
		{"a\n\r", "a\n"},
		{"\r", ""},
		{"a\rb\r", "a\rb"},
		// Todos los "\r" antes del "\n", para que sea idempotente.
		{"x\r\r\ny", "x\ny"},
	}
	for _, c := range cases {
		got := ToLF(c.in)
		if got != c.want {
			t.Errorf("ToLF(%q) = %q, want %q", c.in, got, c.want)
		}
		if again := ToLF(got); again != got {
			t.Errorf("ToLF(ToLF(%q)) = %q, want %q", c.in, again, got)
		}
		if strings.Count(got, "\n") != strings.Count(c.in, "\n") {
			t.Errorf("ToLF(%q) cambió el número de líneas", c.in)
		}
	}
}

// Una fuente sin "\r\n" ni "\r" al final queda igual.
func TestToLFWithoutLineEndingCR(t *testing.T) {
	s := strings.Repeat("línea\n", 100) + "a\rb"
	if got := ToLF(s); got != s {
		t.Fatalf("ToLF cambió una fuente sin CRLF: %q", got)
	}
}
