// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"strings"
	"testing"
	"time"
)

// Cada texto cuesta milisegundos si el recorrido es lineal y decenas de
// segundos si no, así que el límite aguanta una máquina cargada.
func atMost(t *testing.T, name string, run func()) {
	t.Helper()
	start := time.Now()
	run()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("%s: %v", name, took)
	}
}

func TestReferencesAreLinear(t *testing.T) {
	const n = 40000
	d := Read(testDocument(text("[r]: u")))
	for name, in := range map[string]string{
		"ligas anidadas":    strings.Repeat("[", n) + "r" + strings.Repeat("]", n),
		"imágenes anidadas": strings.Repeat("![", n) + "r" + strings.Repeat("]", n),
		"etiquetas vacías":  strings.Repeat("[", n) + "r" + strings.Repeat("][]", n),
		"sin cerrar":        strings.Repeat("[r][", n),
	} {
		atMost(t, name, func() {
			if got := d.Source(in, Lines); got == "" {
				t.Error("vacío")
			}
		})
	}
}
