// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package xref

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/internal/codespan"
	"go.ziradocs.com/core/v2/internal/fence"
)

// refPattern reconoce \ref{label} en cualquier campo de texto.
var refPattern = regexp.MustCompile(`\\ref\{([^}]+)\}`)

// ResolveRefs es la Fase B: recorre doc (ast.Walk) y reescribe cada
// \ref{label} encontrado en TODOS los campos con prosa a un link markdown —
// `[Figura N](#ancla)` / `[Tabla N](#ancla)` — reutilizando el
// inlineLinkPattern ya existente del pipeline inline
// (renderer/sanitizer.go), así que fluye sin cambios por HTML/PDF/DOCX/JSON.
//
// Cubre explícitamente: ContentBlock (Title/Heading/Subtitle), TextElement,
// PointItem, ChecklistItem, ImageElement/TableElement (Caption),
// SpecialBlockElement (Title/Content), QuoteElement (Content/Author/Source),
// GridElement/ColumnElement (Content), y el campo Title (vars-only) de
// Mermaid/PlantUML/Chart/Map. Deliberadamente EXCLUIDO: contenido de código
// (CodeElement.Content, CodeGroupElement.CodeBlocks[].Content) — literal, no
// prosa, resolver ahí corrompería el código; celdas/headers de TableElement
// (datos tabulares, no prosa suelta — seguimiento posible si hay demanda
// real); DirectiveNode (sin campo de prosa).
//
// Un \ref a un label que no existe es un ERROR de build (no un no-op
// silencioso) — mismo principio que un \ref roto en LaTeX.
//
// El idioma del texto generado ("Figura N" vs "Figure N") sale de
// doc.FrontMatter.Lang vía Labels(lang) — ver su doc comment para el
// fallback a "es" cuando no hay front matter o el tag no tiene labels
// propios. Se deriva del propio doc en vez de recibirse como parámetro
// aparte: core/doc.go no da garantías de SemVer sobre el Go API de core/xref
// (solo cli.Options y el schema del AST las tienen), pero un tercer
// parámetro cuyo único valor posible en todo el árbol de llamadas YA está
// en doc era, de cualquier forma, ruido — Transform (el único caller real)
// lo derivaba así mismo antes de pasarlo (hallazgo de code review: ver
// git blame de este comentario).
func ResolveRefs(doc *ast.AST, table Table) error {
	lang := ""
	if doc.FrontMatter != nil {
		lang = doc.FrontMatter.Lang
	}
	labels := Labels(lang)
	unresolvedSet := map[string]bool{}

	err := ast.Walk(doc, func(n ast.Node) error {
		switch v := n.(type) {
		case *ast.ContentBlock:
			v.Title = rewriteRefs(v.Title, table, labels, unresolvedSet)
			v.Heading = rewriteRefs(v.Heading, table, labels, unresolvedSet)
			v.Subtitle = rewriteRefs(v.Subtitle, table, labels, unresolvedSet)
		case *ast.TextElement:
			// Un encabezado legado guarda el <hN> ya armado en Content, así
			// que ahí el \ref resuelto queda como Markdown literal. Si
			// Content sigue siendo el que el parser armó desde la fuente, se
			// reescribe también HeadingSource y se mantiene HeadingContent al
			// día: el renderer vuelve a armar el encabezado desde esa fuente
			// (con las {{variables}} sustituidas) y el enlace sale como en un
			// párrafo. Content se reescribe igual que siempre para los demás
			// consumidores.
			synced := v.IsRawHTML && v.HeadingSource != "" && v.Content == v.HeadingContent
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
			if synced {
				v.HeadingSource = rewriteRefs(v.HeadingSource, table, labels, unresolvedSet)
				v.HeadingContent = v.Content
			}
		case *ast.PointItem:
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
		case *ast.ChecklistItem:
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
		case *ast.ImageElement:
			v.Caption = rewriteRefs(v.Caption, table, labels, unresolvedSet)
		case *ast.TableElement:
			v.Caption = rewriteRefs(v.Caption, table, labels, unresolvedSet)
		case *ast.MathElement:
			v.Caption = rewriteRefs(v.Caption, table, labels, unresolvedSet)
		case *ast.SpecialBlockElement:
			v.Title = rewriteRefs(v.Title, table, labels, unresolvedSet)
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
		case *ast.QuoteElement:
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
			v.Author = rewriteRefs(v.Author, table, labels, unresolvedSet)
			v.Source = rewriteRefs(v.Source, table, labels, unresolvedSet)
		case *ast.GridElement:
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
		case *ast.ColumnElement:
			v.Content = rewriteRefs(v.Content, table, labels, unresolvedSet)
		case *ast.MermaidElement:
			v.Title = rewriteRefs(v.Title, table, labels, unresolvedSet)
		case *ast.PlantUMLElement:
			v.Title = rewriteRefs(v.Title, table, labels, unresolvedSet)
		case *ast.ChartElement:
			v.Title = rewriteRefs(v.Title, table, labels, unresolvedSet)
		case *ast.MapElement:
			v.Title = rewriteRefs(v.Title, table, labels, unresolvedSet)
		}
		return nil
	})
	if err != nil {
		return err
	}

	if len(unresolvedSet) > 0 {
		unresolvedLabels := make([]string, 0, len(unresolvedSet))
		for l := range unresolvedSet {
			unresolvedLabels = append(unresolvedLabels, l)
		}
		sort.Strings(unresolvedLabels)
		return fmt.Errorf("referencia(s) \\ref sin resolver (sin figura/tabla con ese label): %s", strings.Join(unresolvedLabels, ", "))
	}
	return nil
}

// rewriteRefs reemplaza cada \ref{label} de text por su link resuelto. Un
// label no encontrado se deja literal en el texto (para que el mensaje de
// error final sea legible) y se registra en unresolved. labels traduce
// entry.Kind al texto de display en el idioma del documento (ver
// Labels(lang) en labels.go).
//
// Un \ref dentro de código se queda como se escribió y no cuenta: en un code
// span de su línea (`\ref{x}`) o en una cerca de código del campo (el
// cuerpo de un bloque ::: puede traer una), con la regla de internal/fence.
// Es código, como el de un CodeElement, que ResolveRefs ya no mira. Antes se
// resolvía, y uno a un label inexistente hacía fallar el build: un documento
// que explicaba la sintaxis (`\ref{...}`) no compilaba.
func rewriteRefs(text string, table Table, labels map[Kind]string, unresolved map[string]bool) string {
	if text == "" || !strings.Contains(text, `\ref{`) {
		return text
	}
	code := codeRanges(text)
	var b strings.Builder
	last := 0
	for _, m := range refPattern.FindAllStringSubmatchIndex(text, -1) {
		if inRanges(code, m[0]) {
			continue
		}
		b.WriteString(text[last:m[0]])
		label := text[m[2]:m[3]]
		entry, ok := table[label]
		if !ok {
			unresolved[label] = true
			b.WriteString(text[m[0]:m[1]])
		} else {
			fmt.Fprintf(&b, "[%s %d](#%s)", labels[entry.Kind], entry.Number, entry.AnchorID)
		}
		last = m[1]
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

// codeRanges son los tramos de text, como [inicio, fin) en bytes, que son
// código: cada línea de una cerca de código (internal/fence) y cada code span
// de una línea fuera de ellas (CommonMark: una corrida de N backticks que
// cierra otra de exactamente N; un backtick escapado no abre).
func codeRanges(text string) [][2]int {
	if !strings.Contains(text, "`") && !strings.Contains(text, "~~~") {
		return nil
	}
	lines := strings.Split(text, "\n")
	fenced := fence.Lines(lines, nil)
	var out [][2]int
	off := 0
	for i, line := range lines {
		if fenced[i] {
			out = append(out, [2]int{off, off + len(line)})
		} else if strings.Contains(line, "`") {
			bs := []byte(line)
			escaped := func(k int) bool {
				n := 0
				for j := k - 1; j >= 0 && bs[j] == '\\'; j-- {
					n++
				}
				return n%2 == 1
			}
			for _, sp := range codespan.Find(bs, escaped) {
				out = append(out, [2]int{off + sp.OpenStart, off + sp.CloseEnd})
			}
		}
		off += len(line) + 1
	}
	return out
}

// inRanges dice si el byte i cae en uno de ranges.
func inRanges(ranges [][2]int, i int) bool {
	for _, r := range ranges {
		if i >= r[0] && i < r[1] {
			return true
		}
	}
	return false
}
