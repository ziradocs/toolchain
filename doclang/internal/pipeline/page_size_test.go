// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import "testing"

func TestValidateDefaultPageSize(t *testing.T) {
	for in, want := range map[string]string{
		"":         "",
		"A4":       "A4",
		"a4":       "A4",
		" A4 ":     "A4",
		"Letter":   "Letter",
		"letter":   "Letter",
		"LeTtEr\t": "Letter",
	} {
		got, err := ValidateDefaultPageSize(in)
		if err != nil || got != want {
			t.Errorf("ValidateDefaultPageSize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{" ", "Legal", "A3", "A5", "Tabloid", "Carta", "US Letter", "210mm"} {
		if got, err := ValidateDefaultPageSize(in); err == nil {
			t.Errorf("ValidateDefaultPageSize(%q) = %q, want an error", in, got)
		}
	}
}
