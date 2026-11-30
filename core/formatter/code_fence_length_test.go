// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// Con la regla de internal/fence una línea ``` del contenido cierra una cerca
// de tres, así que fmt escribe el bloque con una cerca más larga que la línea
// de solo backticks más larga del contenido (fence.For). Antes escribía
// siempre ```: un ````md que guardaba un ``` salía con ``` y, al releerlo,
// cerraba en el de adentro; una pestaña de code-group con una línea ``` se
// rechazaba. Y una cerca de tildes (~~~mermaid) o una fórmula después de una
// cerca de cuatro sobreviven dos pasadas.
func TestFormat_FencesComeBackTheSame(t *testing.T) {
	docs := func(src string) string {
		doc, _ := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
		out, err := FormatDocument(doc)
		if err != nil {
			t.Fatalf("FormatDocument(%q): %v", src, err)
		}
		return out
	}
	slides := func(src string) string {
		doc, _ := parser.New(util.NewNoop()).Parse(src, "d.slidelang")
		out, err := FormatStrict(doc)
		if err != nil {
			t.Fatalf("FormatStrict(%q): %v", src, err)
		}
		return out
	}
	for name, tc := range map[string]struct {
		src    string
		format func(string) string
		want   string // un trozo de la primera salida
	}{
		"documento, cerca de cuatro":      {"# Uno\n\n````md\n```js\nz\n```\n````\n\nfin\n", docs, "````md\n```js\nz\n```\n````"},
		"documento con frontmatter":       {"---\ntitle: D\n---\n\n# Uno\n\n````md\n```\nx\n```\n````\n", docs, "````md\n```\nx\n```\n````"},
		"documento, ~~~mermaid":           {"# Uno\n\n````js\nx\n````\n\n~~~mermaid\ngraph TD\nA-->B\n~~~\n\nfin\n", docs, "<<mermaid>>"},
		"documento, fórmula y mermaid":    {"# Uno\n\n````js\nx\n````\n\n$$\nx^2\n$$\n\n```mermaid\n```\n\nfin\n", docs, "<<mermaid>>\n<<end>>"},
		"deck, pestaña que guarda un ```": {"---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n:::code-group\n````md [A]\n```\ny\n```\n````\n:::\n", slides, "````md [A]"},
		"deck, cerca de cuatro":           {"---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````python\nx = 1\n````\n\nTexto\n", slides, "TEXT"},
		"documento, cerca de tildes":      {"# Uno\n\n~~~python\n```\nx\n~~~\n", docs, "~~~python\n```\nx\n~~~"},
		// Una ``` exacta seguida de una sección va de tildes, salvo que el
		// documento tenga una ~~~ de texto: esa la cerraría al releer.
		"documento, ``` y una sección":  {"# Uno\n\n````bash\n```js\nz\n```\n\n# S2\n````\n\nfin\n", docs, "~~~bash\n```js"},
		"documento, ~~~ de texto antes": {"# Uno\n\n~~~\n\n````bash\n```js\nz\n```\n\n# S2\n````\n\nfin\n", docs, "````bash\n```js"},
	} {
		t.Run(name, func(t *testing.T) {
			first := tc.format(tc.src)
			if !strings.Contains(first, tc.want) {
				t.Errorf("first pass lacks %q:\n%s", tc.want, first)
			}
			if second := tc.format(first); second != first {
				t.Errorf("not idempotent:\n%s\n---\n%s", first, second)
			}
		})
	}
}

// Un bloque que guarda una línea suelta de backticks y una de tildes (aquí
// por el respaldo: la cerca de nueve sin cierre llega a la primera ```) no
// tiene cerca que se relea igual, porque las dos lo cerrarían por cierre
// corto: fmt lo rechaza por nombre en vez de escribir otro AST.
func TestFormat_CodeWithLoneBacktickAndTildeLinesIsRejected(t *testing.T) {
	src := "# Uno\n\n`````````text\na\n````\nb\n~~~\n```\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
	if n := len(doc.ContentBlocks[0].Elements); n != 1 {
		t.Fatalf("source reads as %d elements, want one code block", n)
	}
	_, err := FormatDocument(doc)
	if err == nil || !strings.Contains(err.Error(), "no code fence reads the block back the same") {
		t.Fatalf("FormatDocument: %v, want the lone-fence rejection", err)
	}
}
