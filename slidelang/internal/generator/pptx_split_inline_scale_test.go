// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"
	"testing"
)

// Un párrafo con muchos tramos es lineal (antes, cuadrático).
func TestPptxSplitInlineScalesLinearly(t *testing.T) {
	if testing.Short() {
		t.Skip("mide tiempos")
	}
	for name, gen := range map[string]func(n int) string{
		"tramos": func(n int) string {
			return strings.Repeat("Texto [a](https://e.com/p?a=1&b=2) y ![i](img/a.png \"t\") *é* ", n)
		},
		"[a](b":        func(n int) string { return strings.Repeat("[a](b", n) },
		"énfasis":      func(n int) string { return strings.Repeat("*a* **b** ", n) },
		"idioma largo": func(n int) string { return "[" + strings.Repeat("*a* ", n) + "]{lang=fr}" },
		// Una cita o un valor de muchas líneas sin formato: antes cada línea
		// copiaba todo lo acumulado.
		"líneas": func(n int) string { return strings.Repeat("lorem ipsum dolor sit amet, consectetur\n", 64*n) },
	} {
		assertLinear(t, name, func(s string) { pptxSplitInline(s) }, gen)
	}
}
