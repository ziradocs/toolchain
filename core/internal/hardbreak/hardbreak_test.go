// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package hardbreak

import (
	"strings"
	"testing"
	"time"
)

func TestMarkResolve(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"", ""},
		{"sin saltos", "sin saltos"},
		{"a<br>b", "a|b"},
		{"a<br/>b<BR />c<Br\t/>d", "a|b|c|d"},
		{"<br>a<br><br>b<br>", "|a||b|"},
		{"a <br> b", "a | b"},
		// Lo que se parece pero no es un salto.
		{"<b r><brx><br x>< br></br>&lt;br&gt;", "<b r><brx><br x>< br></br>&lt;br&gt;"},
		// Barras pegadas al <br>.
		{`a\<br>b`, "a<br>b"},
		{`a\\<br>b`, `a\|b`},
		{`a\\\<br>b`, `a\<br>b`},
		{`a\\\\<br>b`, `a\\|b`},
		{`a\<BR/>b`, "a<BR/>b"},
		// Otra barra del texto no cambia.
		{`C:\\x \* \ <br>y\`, `C:\\x \* \ |y\`},
		// Código.
		{"`a<br>b`<br>c", "`a<br>b`|c"},
		{"``a`<br>``<br>`", "``a`<br>``|`"},
		{"`a<br>b", "`a|b"},
		{"\\`a<br>b`", "\\`a|b`"},
		{"`a\n<br>`", "`a\n|`"},
		{"``\\<br>``\\<br>", "``\\<br>``<br>"},
		// Destinos y títulos de enlaces e imágenes; la etiqueta sí lo lee.
		{`[a<br>b](u<br>v "t<br>t")<br>c`, `[a|b](u<br>v "t<br>t")|c`},
		{`![a<br>b](u<br>v)`, `![a|b](u<br>v)`},
		{`[![a<br>b](i<br>.png)](u<br>v)`, `[![a|b](i<br>.png)](u<br>v)`},
		{`[a](b(<br>)c)<br>`, `[a](b(<br>)c)|`},
		{"[`]`<br>](u<br>)", "[`]`|](u<br>)"},
		{"[a] (u<br>v)", "[a] (u|v)"},
		{"a\nb<br>c\n[x](\ny<br>)", "a\nb|c\n[x](\ny|)"},
	} {
		marked := Mark(tc.text, "\U000F0001")
		if got := Resolve(marked, "\U000F0001", "|"); got != tc.want {
			t.Errorf("Resolve(%q) = %q, se esperaba %q", tc.text, got, tc.want)
		}
		if got := Literal(marked, "\U000F0001"); got != tc.text {
			t.Errorf("Literal(%q) = %q", tc.text, got)
		}
		if got := Present(tc.text); got != (marked != tc.text) {
			t.Errorf("Present(%q) = %v no coincide con Mark", tc.text, got)
		}
		// También después del escape de HTML.
		escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
		if got, want := Resolve(escape(marked), "\U000F0001", "|"), escape(tc.want); got != want {
			t.Errorf("Resolve(%q) escapado = %q, se esperaba %q", tc.text, got, want)
		}
	}
}

// La barra con la que termina el valor de una variable no es un escape del <br>
// que sigue, y una marca sin su <br> desaparece.
func TestResolveCountsOnlyMarkedBackslashes(t *testing.T) {
	const m = "\U000F0001"
	marked := strings.Replace(Mark(`V<br>V\<br>V\\<br>`, m), "V", `C:\`, -1)
	if got := Resolve(marked, m, "|"); got != `C:\|C:\<br>C:\\|` {
		t.Errorf("%q", got)
	}
	for text, want := range map[string]string{m: "", "a" + m + "b": "ab", "<br" + m + "x>": "<brx>", "<br" + m + m + ">": "<br>", "<br" + m: "<br"} {
		if got := Resolve(text, m, "|"); got != want {
			t.Errorf("Resolve(%q) = %q, se esperaba %q", text, got, want)
		}
	}
}

func TestCutPrefix(t *testing.T) {
	const m = "\U000F0001"
	for text, want := range map[string]string{"<br>a": "a", "<BR />": "", "<br><br>": "<br>"} {
		if got, ok := CutPrefix(Mark(text, m), m); !ok || Literal(got, m) != want {
			t.Errorf("CutPrefix(%q) = %q, %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "<b", "<br", "<bra", " <br>", `\<br>`, `\\<br>`, "`<br>`"} {
		if got, ok := CutPrefix(Mark(text, m), m); ok {
			t.Errorf("CutPrefix(%q) = %q", text, got)
		}
	}
	if _, ok := CutPrefix("<br>a", m); ok {
		t.Error("cortó un <br> sin marca")
	}
}

// Un texto largo con muchas aperturas sin cierre no es cuadrático.
func TestMarkScale(t *testing.T) {
	for _, unit := range []string{"<br>", `\`, "`<br>", "``\\`<br>", "[<br>", "![[<br>](", "[a](<br>", "<br"} {
		start := time.Now()
		Resolve(Mark(strings.Repeat(unit, 40000)+"<br>", "\U000F0001"), "\U000F0001", "|")
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%q: %v", unit, d)
		}
	}
}
