// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// Un bloque de código que guarda una línea ``` sale en el Markdown con una
// cerca más larga, para que ningún visor lo cierre ahí. Antes la cerca era
// siempre ```.
func TestMarkdownCodeFenceIsLongerThanItsContent(t *testing.T) {
	for content, want := range map[string]string{
		"x":                         "```",
		"```ts\nx\n```":             "````",
		"  ````  \n```":             "~~~", // ``` suelta después de la ````
		"```ts renewals.ts\nexport": "```",
		// Una ``` suelta cerraría una cerca de cuatro al releerla con doclang
		// (cierre corto): va de tildes.
		"a\n```":      "~~~",
		"a\n```\n~~~": "````",
		// Una ``` y después una sección: columnOpenCut podría cortarla según lo
		// que venga después en el documento.
		"```js\nx\n```\n## B": "~~~",
	} {
		if got := markdownCodeFence(content); got != want {
			t.Errorf("markdownCodeFence(%q) = %q, want %q", content, got, want)
		}
	}
}

// Un CODE strict que guarda una ``` suelta sale en el Markdown con una cerca
// de tildes: con backticks (````md … ````) es correcto para CommonMark, pero
// doclang lo relee con cierre corto como un código, un texto y otro código.
func TestMarkdownCodeWithLoneBacktickLineReadsBack(t *testing.T) {
	// El core publicado todavía lee ~~~ como texto: ahí no hay cómo releerlo.
	if !codeBlocksOf(parseDocLang(t, "# A\n\n~~~md\na\n```\nb\n~~~\n")).equal("a\n```\nb") {
		t.Skip("this core does not read a tilde fence")
	}
	src := "---\nmode: strict\ntitle: T\n---\n\nSECTION \"Uno\"\n\n  CODE md\n    a\n    ```\n    b\n"
	md := generateMarkdownFromSource(t, src, GeneratorOptions{})
	if !strings.Contains(md, "~~~md\na\n```\nb\n") {
		t.Fatalf("the block is not written with a tilde fence:\n%s", md)
	}
	codes := codeBlocksOf(parseDocLang(t, md))
	if !codes.equal("a\n```\nb") {
		t.Errorf("the Markdown reads back as %q, want one code block:\n%s", codes, md)
	}
}

type codeBlocks []string

// codeBlocksOf son los contenidos de los bloques de código de doc.
func codeBlocksOf(doc *ast.AST) codeBlocks {
	var codes codeBlocks
	for _, b := range doc.ContentBlocks {
		for _, e := range b.Elements {
			if c, ok := e.(*ast.CodeElement); ok {
				codes = append(codes, c.Content)
			}
		}
	}
	return codes
}

// equal dice si hay un solo bloque y su contenido, sin los espacios de las
// orillas, es want.
func (c codeBlocks) equal(want string) bool {
	return len(c) == 1 && strings.TrimSpace(c[0]) == want
}
