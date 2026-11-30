// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"fmt"
	"reflect"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// readBackError dice que la salida de fmt no se relee como el documento que
// se formateó: Block y Element (desde 1; 0 si la diferencia es la cantidad)
// señalan el primero que cambia.
type readBackError struct {
	Block, Element int
	NodeType       string
}

func (e *readBackError) Error() string {
	where := fmt.Sprintf("block %d", e.Block)
	if e.Element > 0 {
		where += fmt.Sprintf(", element %d (%s)", e.Element, e.NodeType)
	}
	return "the formatted output does not read back as the same document (" + where +
		" changes); nothing was written"
}

// ReadsBack relee out con el mismo parser con que se leyó in (ParseDocument
// si document, Parse si no) y compara los bloques de contenido sin
// posiciones. Devuelve un *readBackError si no son iguales: fmt no escribe
// algo que se lee distinto. Lo usan los fmt de slidelang y doclang antes de
// escribir, porque el formatter decide cada elemento por separado y algunas
// lecturas dependen del documento completo (una cerca de código que openCut
// corta según lo que viene después, un ::: dentro de una cerca en una
// columna de grid).
func readsBack(in *ast.AST, out, name string, document bool) error {
	p := parser.New(util.NewNoop())
	var got *ast.AST
	if document {
		got, _ = p.ParseDocument(out, name)
	} else {
		got, _ = p.Parse(out, name)
	}
	want := blocksWithoutPositions(in)
	have := blocksWithoutPositions(got)
	if reflect.DeepEqual(want, have) {
		return nil
	}
	if len(want) != len(have) {
		return &readBackError{Block: min(len(want), len(have)) + 1}
	}
	for i := range want {
		if reflect.DeepEqual(want[i], have[i]) {
			continue
		}
		we, _ := want[i].(map[string]any)["elements"].([]any)
		he, _ := have[i].(map[string]any)["elements"].([]any)
		for k := 0; k < len(we) || k < len(he); k++ {
			if k < len(we) && k < len(he) && reflect.DeepEqual(we[k], he[k]) {
				continue
			}
			nodeType := ""
			if k < len(we) {
				nodeType, _ = we[k].(map[string]any)["type"].(string)
			}
			return &readBackError{Block: i + 1, Element: k + 1, NodeType: nodeType}
		}
		return &readBackError{Block: i + 1}
	}
	return &readBackError{Block: 1}
}

// blocksWithoutPositions son los bloques de contenido de doc como JSON
// genérico, sin las posiciones (position, endPosition, rowPositions), que
// cambian al reescribir el texto.
func blocksWithoutPositions(doc *ast.AST) []any {
	if doc == nil {
		return nil
	}
	raw, err := json.Marshal(doc.ContentBlocks)
	if err != nil {
		return nil
	}
	var blocks []any
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	for _, b := range blocks {
		dropPositions(b)
		if m, ok := b.(map[string]any); ok {
			for _, field := range inferredBlockFields {
				delete(m, field)
			}
		}
		dropInferred(b)
	}
	return blocks
}

// inferredBlockFields son los campos de un bloque que el parser infiere de
// su lugar en el documento y no del texto del autor, así que pueden cambiar
// al releer sin que cambie nada de lo que se ve:
//
//   - blockType: el tipo de una lámina flex sin tipo. Strict lo escribe
//     explícito, y la última lámina "content" de un deck flex se relee como
//     "closing" desde antes de readsBack.
var inferredBlockFields = []string{"blockType"}

// inferredElementFields son, por tipo de elemento, los campos que el parser
// infiere de los elementos vecinos:
//
//   - image.context (hero, standalone, content, gallery, title): sale de las
//     líneas que hay antes y después de la imagen en la lámina o la sección
//     (detectImageContext). Está deprecado y ningún renderer lo usa: el HTML y
//     el DOCX de un documento no cambian con él. fmt quita un *** o junta
//     líneas en blanco, y la imagen se relee con otro context.
var inferredElementFields = map[string][]string{
	"image": {"context"},
}

func dropInferred(v any) {
	switch x := v.(type) {
	case map[string]any:
		if t, ok := x["type"].(string); ok {
			for _, field := range inferredElementFields[t] {
				delete(x, field)
			}
		}
		for _, c := range x {
			dropInferred(c)
		}
	case []any:
		for _, c := range x {
			dropInferred(c)
		}
	}
}

func dropPositions(v any) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "position")
		delete(x, "endPosition")
		delete(x, "rowPositions")
		for _, c := range x {
			dropPositions(c)
		}
	case []any:
		for _, c := range x {
			dropPositions(c)
		}
	}
}
