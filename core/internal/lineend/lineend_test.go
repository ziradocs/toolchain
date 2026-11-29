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
		// Un "\r" que no va antes de un "\n" no es final de línea.
		{"a\rb\rc", "a\rb\rc"},
		{"a\rb\r\nc", "a\rb\nc"},
		{"a\nb\r", "a\nb\r"},
		{"a\r\nb\r", "a\nb\r"},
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

// Una fuente sin "\r\n" queda igual.
func TestToLFWithoutCRLF(t *testing.T) {
	s := strings.Repeat("línea\n", 100) + "a\rb\r"
	if got := ToLF(s); got != s {
		t.Fatalf("ToLF cambió una fuente sin CRLF: %q", got)
	}
}
