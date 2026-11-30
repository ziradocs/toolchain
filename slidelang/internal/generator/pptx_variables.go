// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package generator

import (
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// {{variables}} en el texto del PPTX.
//
// El HTML de slidelang sustituye las variables en la fuente de cada campo con
// renderer.ProcessVariables y el mapa de FrontMatterNode.BuildVariables, y
// después corre el Markdown inline (data.convertElement y slideHeaderLine).
// slidelang no usa el código literal de doclang, así que el HTML también
// sustituye dentro de un code span y de un bloque de código. El PPTX escribía
// esos campos tal cual: el título, el cuerpo, las listas, las celdas, los
// pies de figura y el resto decían `{{n}}` donde el HTML decía el valor.
//
// pptxBlockWithVariables hace lo mismo sobre una copia del bloque, campo por
// campo y con los mismos campos que sustituye el HTML, antes de que el PPTX
// mida, parta o escriba el texto. Así el PPTX de un deck con variables es el
// mismo que el del deck con los valores escritos a mano. Lo que el PPTX ya
// sustituía donde lo lee (el fondo de @background, la configuración de un
// mapa) no se toca acá, para no sustituirlo dos veces: un valor que trae
// `{{otra}}` queda literal, como en el HTML.
//
// Un valor no mete estructura. En la prosa (un párrafo, un item, una celda,
// el cuerpo de una cita, un quiz, una métrica) el HTML escribe el salto de
// línea de un valor como un <br>; el PPTX lo escribe como un <a:br/> dentro
// del mismo párrafo, sin abrir otro párrafo ni otro item. En los campos que
// el HTML escribe en una línea (el título y el resto del encabezado del
// slide, un encabezado ###, la atribución de una cita, un pie de figura, el
// título de una gráfica o un diagrama), donde el salto se ve como un
// espacio, el PPTX escribe un espacio.

// pptxBlockWithVariables devuelve block, o una copia, con las {{variables}}
// del encabezado y de cada elemento sustituidas como en el HTML. No toca
// block: el AST es del caller y otro formato del mismo build lo vuelve a
// leer.
func pptxBlockWithVariables(block *ast.ContentBlock, variables map[string]interface{}) *ast.ContentBlock {
	if len(variables) == 0 {
		return block
	}
	v := pptxVariables{
		flat: pptxFlatVariables(variables),
	}
	v.prose = pptxSubstituter(variables)
	v.line = pptxSubstituter(v.flat)
	c := *block
	c.Title = v.line(block.Title)
	c.Heading = v.line(block.Heading)
	c.Subtitle = v.line(block.Subtitle)
	c.Kicker = v.line(block.Kicker)
	if block.Elements != nil {
		c.Elements = make([]ast.Element, len(block.Elements))
		for i, elem := range block.Elements {
			c.Elements[i] = v.element(elem)
		}
	}
	return &c
}

// pptxVariables son las dos formas de sustituir de un deck: prose para la
// prosa, con los saltos de línea de cada valor, y line para un campo de una
// línea, con flat, donde esos saltos son espacios.
type pptxVariables struct {
	flat        map[string]interface{}
	prose, line func(string) string
}

// pptxFlatVariables es variables con cada valor cuyo texto (`%v`, como lo
// escribe renderer.ProcessVariables) tiene un salto de línea escrito en una
// línea (pptxFlatAny: cada texto, también los de una lista o un mapa, con
// pptxFlatten). Devuelve variables si ningún valor tiene un salto.
func pptxFlatVariables(variables map[string]interface{}) map[string]interface{} {
	var flat map[string]interface{}
	for k, val := range variables {
		s := fmt.Sprintf("%v", val)
		if !strings.ContainsAny(s, "\r\n") {
			continue
		}
		if flat == nil {
			flat = make(map[string]interface{}, len(variables))
			for k2, v2 := range variables {
				flat[k2] = v2
			}
		}
		// Los textos de adentro primero, para que el salto final de uno no
		// deje un espacio antes del "]"; después lo que quede en el texto
		// entero, como el salto de una clave de mapa (revisión de #594).
		flat[k] = pptxFlatten(fmt.Sprintf("%v", pptxFlatAny(val)))
	}
	if flat == nil {
		return variables
	}
	return flat
}

// pptxFlatten escribe en una línea el texto s de un valor, con la regla de
// los encabezados de core (oneLineValue en core/renderer): sus saltos de línea
// del principio y del final se van, y cada salto o cada secuencia de saltos de
// adentro (con las líneas vacías y los espacios que los rodean) es un solo
// espacio.
func pptxFlatten(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	var parts []string
	for _, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), "\n") {
		if strings.TrimSpace(line) != "" {
			parts = append(parts, line)
		}
	}
	for i := range parts {
		if i > 0 {
			parts[i] = strings.TrimLeft(parts[i], " \t")
		}
		if i < len(parts)-1 {
			parts[i] = strings.TrimRight(parts[i], " \t")
		}
	}
	return strings.Join(parts, " ")
}

// pptxSubstituter es renderer.ProcessVariables con variables fijas, la misma
// función que usa el HTML, sin pasar por el regex un texto que no tiene
// `{{`.
func pptxSubstituter(variables map[string]interface{}) func(string) string {
	return func(s string) string {
		if !strings.Contains(s, "{{") {
			return s
		}
		return renderer.ProcessVariables(s, variables)
	}
}

// element devuelve elem, o una copia, con sus campos de texto sustituidos
// como los sustituye data.convertElement. Un tipo que el PPTX no escribe, o
// uno sin texto que el HTML sustituya (un mapa, que sustituye
// BuildMapConfig, o una directiva), sale igual.
func (v pptxVariables) element(elem ast.Element) ast.Element {
	prose, line := v.prose, v.line
	switch e := elem.(type) {
	case *ast.HeadingElement:
		// Se baja a la forma legada antes de sustituir, como la baja
		// pptxAddElement, para armarlo desde su fuente con HeadingContentHTML.
		return v.text(renderer.LegacyHeadingElement(e))
	case *ast.TextElement:
		return v.text(e)
	case *ast.PointsElement:
		c := *e
		c.Items = pptxPointItemsWithVariables(e.Items, prose)
		return &c
	case *ast.ChecklistElement:
		c := *e
		c.Items = pptxChecklistItemsWithVariables(e.Items, prose)
		return &c
	case *ast.TableElement:
		c := *e
		c.Headers = pptxMapStrings(e.Headers, prose)
		if e.Rows != nil {
			c.Rows = make([][]string, len(e.Rows))
			for i, row := range e.Rows {
				c.Rows[i] = pptxMapStrings(row, prose)
			}
		}
		if e.Cells != nil {
			c.Cells = make([][]ast.TableCell, len(e.Cells))
			for i, row := range e.Cells {
				if row == nil {
					continue
				}
				c.Cells[i] = make([]ast.TableCell, len(row))
				for j, cell := range row {
					cell.Content = prose(cell.Content)
					c.Cells[i][j] = cell
				}
			}
		}
		c.Caption = line(e.Caption)
		return &c
	case *ast.ImageElement:
		c := *e
		c.Source = prose(e.Source)
		c.Alt = line(e.Alt)
		c.Title = line(e.Title)
		c.Caption = line(e.Caption)
		return &c
	case *ast.QuoteElement:
		c := *e
		c.Content = prose(e.Content)
		c.Author = line(e.Author)
		c.Source = line(e.Source)
		return &c
	case *ast.QuizElement:
		c := *e
		c.Question = prose(e.Question)
		c.Options = pptxMapStrings(e.Options, prose)
		c.Explanation = prose(e.Explanation)
		return &c
	case *ast.PollElement:
		c := *e
		c.Question = prose(e.Question)
		c.Options = pptxMapStrings(e.Options, prose)
		return &c
	case *ast.MetricElement:
		c := *e
		c.Label = prose(e.Label)
		c.Value = prose(e.Value)
		c.Delta = prose(e.Delta)
		c.Caption = prose(e.Caption)
		return &c
	case *ast.CodeElement:
		// Como el HTML de slidelang, que no usa el código literal: el
		// bloque de código también lleva el valor. El nombre de archivo
		// no, igual que en el HTML (CodeFilename).
		c := *e
		c.Content = prose(e.Content)
		return &c
	case *ast.ChartElement:
		c := *e
		c.Title = line(e.Title)
		c.Series = pptxMapStrings(e.Series, line)
		c.Labels = pptxMapStrings(e.Labels, line)
		return &c
	case *ast.MermaidElement:
		c := *e
		c.Content = prose(e.Content)
		c.Title = line(e.Title)
		return &c
	case *ast.PlantUMLElement:
		c := *e
		c.Content = prose(e.Content)
		c.Title = line(e.Title)
		return &c
	case *ast.MathElement:
		// La fórmula es LaTeX y el HTML no la sustituye; el pie sí.
		c := *e
		c.Caption = line(e.Caption)
		return &c
	}
	return elem
}

// text es element para un TextElement. Un encabezado (RawHTML) se vuelve a
// armar desde su fuente con renderer.HeadingContentHTML, el mismo que usa el
// HTML, con los saltos de línea de los valores como espacio, y
// pptxTextContent lo lee de ahí. Un párrafo se sustituye sobre su fuente.
func (v pptxVariables) text(e *ast.TextElement) *ast.TextElement {
	if !strings.Contains(e.Content, "{{") && !strings.Contains(e.HeadingSource, "{{") {
		return e
	}
	c := *e
	if e.IsRawHTML {
		c.Content = renderer.HeadingContentHTML(e, v.flat)
	} else {
		c.Content = v.prose(e.Content)
	}
	return &c
}

func pptxMapStrings(in []string, f func(string) string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = f(s)
	}
	return out
}

func pptxPointItemsWithVariables(items []ast.PointItem, f func(string) string) []ast.PointItem {
	if items == nil {
		return nil
	}
	out := make([]ast.PointItem, len(items))
	for i, item := range items {
		item.Content = f(item.Content)
		item.SubPoints = pptxPointItemsWithVariables(item.SubPoints, f)
		out[i] = item
	}
	return out
}

func pptxChecklistItemsWithVariables(items []ast.ChecklistItem, f func(string) string) []ast.ChecklistItem {
	if items == nil {
		return nil
	}
	out := make([]ast.ChecklistItem, len(items))
	for i, item := range items {
		item.Content = f(item.Content)
		item.SubItems = pptxChecklistItemsWithVariables(item.SubItems, f)
		out[i] = item
	}
	return out
}

// pptxFlatAny es v con cada texto, también los de una lista o un mapa (claves
// incluidas) a cualquier profundidad, escrito en una línea (pptxFlatten): así "%v" de una
// lista ["uno\ndos\n"] es "[uno dos]" y no "[uno dos ]".
func pptxFlatAny(v interface{}) interface{} {
	switch x := v.(type) {
	case string:
		return pptxFlatten(x)
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = pptxFlatAny(e)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(x))
		for k, e := range x {
			out[pptxFlatten(k)] = pptxFlatAny(e)
		}
		return out
	case map[interface{}]interface{}:
		out := make(map[interface{}]interface{}, len(x))
		for k, e := range x {
			out[pptxFlatAny(k)] = pptxFlatAny(e)
		}
		return out
	}
	return v
}
