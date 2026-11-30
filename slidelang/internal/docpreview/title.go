// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package docpreview

import (
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// Title es el título de la vista previa de doc, con la cadena de respaldo de
// la vista previa del MCP de doclang (DocumentTitle en
// doclang/internal/generator/title.go, con una fuente en memoria):
//
//  1. el `title:` del frontmatter, si no está vacío ni es de puros espacios
//     (uno así cuenta como no declarado), tal cual;
//  2. el texto del primer `#` del nivel superior del documento (el Heading del
//     bloque "title"), con las {{variables}} del frontmatter sustituidas fuera
//     de los code spans y los saltos de línea de cada valor como espacio, si no
//     queda vacío;
//  3. "": una fuente en memoria no tiene nombre de archivo. El renderer de core
//     pone entonces "Document" en el <title> y deja vacíos el encabezado y el
//     pie de la vista de página.
//
// Antes el playground pasaba el `title:` tal cual: un `title: "   "` dejaba el
// <title> en blanco y un documento sin `title:` no tomaba el de su `#`.
func Title(doc *ast.AST) string {
	if doc == nil {
		return ""
	}
	if doc.FrontMatter != nil && strings.TrimSpace(doc.FrontMatter.Title) != "" {
		return doc.FrontMatter.Title
	}
	for _, block := range doc.ContentBlocks {
		if block.BlockType == "title" && block.Heading != "" {
			if title := headingTitle(doc, block.Heading); strings.TrimSpace(title) != "" {
				return title
			}
			break
		}
	}
	return ""
}

// headingTitle es heading como lo muestra el cuerpo: con las {{variables}}
// del frontmatter sustituidas fuera de los code spans, y cada salto de línea
// de un valor como un espacio (fieldVariables con flatVariables en doclang).
func headingTitle(doc *ast.AST, heading string) string {
	if !strings.Contains(heading, "{{") || doc.FrontMatter == nil {
		return heading
	}
	vars := doc.FrontMatter.BuildVariables()
	flat := make(map[string]interface{}, len(vars))
	for k, v := range vars {
		if s, ok := v.(string); ok {
			v = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(s)
		}
		flat[k] = v
	}
	var b strings.Builder
	last := 0
	for _, sp := range codeSpans(heading) {
		b.WriteString(renderer.ProcessVariables(heading[last:sp[0]], flat))
		b.WriteString(heading[sp[0]:sp[1]])
		last = sp[1]
	}
	b.WriteString(renderer.ProcessVariables(heading[last:], flat))
	return b.String()
}

// codeSpans son los code spans de s, como [inicio, fin): una racha de N
// backticks que cierra la siguiente racha de exactamente N (CommonMark). Un
// backtick precedido por una barra invertida no abre.
func codeSpans(s string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(s); {
		if s[i] != '`' || i > 0 && s[i-1] == '\\' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		n, end := j-i, -1
		for k := j; k < len(s); {
			if s[k] != '`' {
				k++
				continue
			}
			m := k
			for m < len(s) && s[m] == '`' {
				m++
			}
			if m-k == n {
				end = m
				break
			}
			k = m
		}
		if end < 0 {
			i = j
			continue
		}
		spans = append(spans, [2]int{i, end})
		i = end
	}
	return spans
}
