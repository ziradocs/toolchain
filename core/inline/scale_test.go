// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"math/rand"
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

func TestBareLinksAreLinear(t *testing.T) {
	const n = 100000
	for _, in := range []string{
		strings.Repeat("_www.a", n) + "_b_c",
		strings.Repeat("www.a-", n),
		strings.Repeat("_www.a.b_c", n),
	} {
		atMost(t, in[:12], func() { Scan(in, Lines) })
	}
}

// domainRun da lo mismo empezando la lectura en cada punto del texto.
func TestDomainRun(t *testing.T) {
	pieces := []string{"a", "b", ".", "_", "-", "ñ", "1", "/", " "}
	r := rand.New(rand.NewSource(2))
	for n := 0; n < 20000; n++ {
		var b strings.Builder
		for i := 0; i < 12; i++ {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		s := b.String()
		var run domainRun
		for i := range s {
			if got, want := run.length(s, i), new(domainRun).length(s, i); got != want {
				t.Fatalf("%q en %d: %d, quería %d", s, i, got, want)
			}
		}
	}
}
