// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package fence

import (
	"strings"
	"testing"
	"time"
)

func TestOpenAndCloses(t *testing.T) {
	for _, tc := range []struct {
		line  string
		ok    bool
		char  byte
		n     int
		info  string
		close []string // líneas que la cierran
		keep  []string // líneas que no
	}{
		{"```python", true, '`', 3, "python", []string{"```", "````", "  ```  "}, []string{"``", "```js", "~~~"}},
		{"````md", true, '`', 4, "md", []string{"````", "`````"}, []string{"```"}},
		{"~~~mermaid", true, '~', 3, "mermaid", []string{"~~~", "~~~~"}, []string{"```", "~~"}},
		{"``", false, 0, 0, "", nil, nil},
		{"texto", false, 0, 0, "", nil, nil},
	} {
		f, ok := Open(strings.TrimSpace(tc.line))
		if ok != tc.ok || ok && (f.Char != tc.char || f.Len != tc.n || f.Info != tc.info) {
			t.Errorf("Open(%q) = %+v %v", tc.line, f, ok)
			continue
		}
		for _, c := range tc.close {
			if !f.Closes(strings.TrimSpace(c)) {
				t.Errorf("%q should close %q", c, tc.line)
			}
		}
		for _, c := range tc.keep {
			if f.Closes(strings.TrimSpace(c)) {
				t.Errorf("%q should not close %q", c, tc.line)
			}
		}
	}
}

func TestEndAndLines(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want string // una marca por línea: c código, . no
	}{
		{"````md\n```\nx\n```\n````\ntexto", "ccccc."},
		{"````js\nx\n```\ntexto", "ccc."}, // respaldo: la primera ``` exacta
		{"```js\nx\ntexto", "ccc"},        // sin cierre: hasta el final
		{"~~~js\nx\ntexto", "..."},        // una de tildes sin cierre es texto
		{"~~~js\nx\n~~~~\ntexto", "ccc."},
		{"a\n```\nb\n```\n```\nc", ".ccccc"}, // la tercera ``` abre otra sin cierre
		// Cierre corto: la ``` suelta cierra la de cuatro, aunque más abajo
		// haya otra ```` (con o sin info string).
		{"````\na\n```\nt\n````\nb\n````", "ccc.ccc"},
		{"````\na\n```\nt\n````md\nb\n````", "ccc.ccc"},
		// Una ``` que cierra una cerca de adentro no es un cierre corto.
		{"````md\n```js\nz\n```\n## x\n````\nt", "cccccc."},
		{"````md\n```\nz\n```\n## x\n````\nt", "cccccc."},
		// Sobra una ``` después de que cada apertura con info string toma la
		// suya: la primera que queda es la suelta, y lo que sigue es otra
		// cerca, con lenguaje o sin él.
		{"````\na\n```\nt\n```python\nb\n```\nu\n````\nv", "ccc.ccc.cc"},
		{"````\na\n```\nt\n```\nb\n```\nu\n````\nv", "ccc.ccc.cc"},
		// Una ```` sin cierre propio que guarda un bloque completo cierra en el
		// respaldo si llega a otra lámina y su cierre de CommonMark es de una
		// pareja de más abajo (openCut); sin otra lámina en medio, o bien
		// cerrada, sigue siendo CommonMark.
		{"````md\n```py\nx\n```\n---\n````\nb\n````", "cccc.ccc"},
		{"````md\n```py\nx\n```\n## Dos\n````md\nb\n````", "cccc.ccc"},
		{"````md\n```py\nx\n```\nt\n````\nb\n````", "cccccc.c"},
		{"````md\n```py\nx\n```\n````\nt\n````\nb\n````", "ccccc.ccc"},
	} {
		lines := strings.Split(tc.src, "\n")
		var got strings.Builder
		for _, c := range Lines(lines, nil) {
			if c {
				got.WriteByte('c')
			} else {
				got.WriteByte('.')
			}
		}
		if got.String() != tc.want {
			t.Errorf("%q: %s, want %s", tc.src, got.String(), tc.want)
		}
	}
}

func TestFor(t *testing.T) {
	for content, want := range map[string]string{
		"x":                        "```",
		"```js\nx\n```":            "````",
		"````\n```\n`````":         "``````",
		"~~~":                      "```",
		"a\n```":                   "~~~",  // la ``` suelta cerraría una de cuatro: va de tildes
		"a\n```\n~~~":              "",     // una ``` y una ~~~ sueltas: ninguna se relee igual
		"```js\nx\n```\n## B":      "~~~",  // ``` y después una sección: openCut podría cortarla
		"```js\nx\n```\n~~~\n## B": "````", // y una ~~~ suelta: backticks, y fmt relee el documento
	} {
		got, ok := For(content)
		if got != want || ok != (want != "") {
			t.Errorf("For(%q) = %q, %v, want %q", content, got, ok, want)
		}
	}
}

// Miles de cercas que no cierran con CommonMark, de cualquier largo (9, 20 y
// 100 caracteres, más que los que el índice guardaba por grupo), no recorren
// el texto una vez cada una: el índice responde con un árbol de segmentos.
func TestIndexScalesLinearly(t *testing.T) {
	for _, n := range []int{4, 9, 20, 100} {
		for _, pattern := range []string{
			strings.Repeat("`", n) + "js\nx\n```\n",
			strings.Repeat("~", n+11) + " x\n" + strings.Repeat("~", n) + "\n",
			strings.Repeat("`", n+11) + "py\n" + strings.Repeat("`", n) + "\n```\n",
			strings.Repeat("`", n) + "md\n```py\nx\n```\nt\n", // sin cierre propio (openCut)
		} {
			// Con y sin una línea larga al final, que es el cierre de
			// CommonMark de todas: ninguna cerca recorre lo que queda hasta ella.
			for _, tail := range []string{"", strings.Repeat(string(pattern[0]), 300)} {
				lines := strings.Split(strings.Repeat(pattern, 20000)+tail, "\n")
				start := time.Now()
				marks := Lines(lines, nil)
				if d := time.Since(start); d > 5*time.Second {
					t.Fatalf("n=%d: Lines took %v on %d lines", n, d, len(lines))
				}
				if pattern[0] == '`' && !marks[0] {
					t.Fatalf("n=%d: the first fence is not marked", n)
				}
			}
		}
	}
}
