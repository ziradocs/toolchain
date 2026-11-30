// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"fmt"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/anchors"
	"go.ziradocs.com/core/v2/xref"
)

// AnchorCollisionRule avisa de los ids que un documento todavía puede
// repetir (issue #554). El parser deja únicos los ids de encabezado que
// deriva del texto y les hace evitar los de las etiquetas de referencia
// cruzada, pero un id declarado no se mueve: un `id:` del autor (strict) y
// el id de una etiqueta (`label:`, xref.AnchorID) se quedan como están. Así
// que en un documento pueden quedar repetidos:
//
//   - ANCHOR001: un encabezado y una etiqueta (un `id: eq-euler` y una
//     ecuación con `label: "eq:euler"`). El HTML repite el id y el \ref, o un
//     vínculo a mano, llega al primero de los dos.
//   - ANCHOR002: dos etiquetas distintas con el mismo id (`fig:a` y
//     `Fig: A!` dan fig-a). xref.AssignNumbers solo rechaza el label exacto
//     repetido.
//   - ANCHOR003: dos encabezados (dos `id:` iguales del autor).
//   - ANCHOR004: una etiqueta sin caracteres para un id (`日本`): el objeto
//     sale con id="" y el \ref con href="#".
//
// Son avisos, no errores: esos documentos compilan y siguen compilando. La
// regla no cambia el AST ni ninguna salida; solo informa.
//
// Mira lo que se dibuja, no las marcas de `id:` (HeadingAnchorDeclared es
// solo de memoria y un --filter la pierde): los ids de los encabezados de
// nivel 2-6 tal como están en el AST (anchors.WalkDocument y
// anchors.HeadingID, el mismo recorrido del parser y del renderer) y el id de
// cada etiqueta que xref numeró (Number > 0), que es la única a la que el
// HTML le pone id y la única a la que un \ref puede llevar. Los títulos de
// sección no cuentan: renderer.DocumentSectionAnchors les hace evitar los
// dos, así que nunca repiten. El aviso va en el segundo elemento y nombra al
// primero, que es al que llegan los vínculos: por su etiqueta o por el texto
// del encabezado, no por su línea, porque la posición del aviso se lleva al
// archivo de un @include después del lint y una línea escrita en el mensaje
// quedaría contada sobre el contenido expandido.
//
// En SlideLang corren ANCHOR001, ANCHOR002 y ANCHOR004, siempre en la
// etiqueta. El HTML de un deck le pone a una figura, una tabla o una ecuación
// numerada el mismo id que en un documento, para que su \ref llegue a su
// lámina, pero los encabezados del deck no evitan los ids de las etiquetas,
// así que un encabezado y una etiqueta (`### Intro` y
// `label: "heading:intro"` comparten heading-intro) o dos etiquetas pueden
// repetir un id, y un vínculo llega al primero de los dos. Cuentan solo los
// encabezados que el generador de slides dibuja con id: los de la lámina y
// los de una columna de grid (slideHeadings). Un `### x` dentro de un bloque
// ::: sale como texto del bloque, sin id, aunque el AST lo traiga como
// encabezado. Una etiqueta sin caracteres para un id (ANCHOR004) sale sin id
// en un deck, no con id="", así que el mensaje es otro que en un documento.
// ANCHOR003 no se da en un deck: un encabezado no tiene id: y su id sale
// único del conteo. Una etiqueta con el id de un elemento del visor
// (ANCHOR005) la avisa slidelang, que es quien sabe qué ids usa su visor.
//
// DialectAny (quien llama no declaró dialecto) se comporta como SlideLang, y
// es una decisión: todo caller del árbol que no declara dialecto es de
// SlideLang (el CLI, el MCP y el WASM de slidelang), y lo que corre ahí
// también es un problema en un documento. ANCHOR003 daría un mensaje de
// documento en un deck.
type AnchorCollisionRule struct {
	dialect Dialect
}

func (r *AnchorCollisionRule) setDialect(d Dialect) {
	r.dialect = d
}

// anchorOwner es un elemento que el HTML dibuja con id: un encabezado de
// nivel 2-6 o un objeto etiquetado.
type anchorOwner struct {
	id      string
	heading bool
	text    string // texto del encabezado, si el AST lo trae
	label   string // etiqueta del objeto
	kind    string // "figure", "table" o "equation"
	pos     diagnostics.Position
}

func (r *AnchorCollisionRule) Check(node ast.Node) []diagnostics.Diagnostic {
	doc, ok := node.(*ast.AST)
	if !ok {
		return nil
	}
	if r.dialect == DialectDocuments {
		return documentAnchorDiagnostics(anchorOwners(doc, func(heading func(ast.Element)) {
			anchors.WalkDocument(doc, nil, heading)
		}))
	}
	return slideAnchorDiagnostics(anchorOwners(doc, func(heading func(ast.Element)) {
		slideHeadings(doc, heading)
	}))
}

// slideHeadings visita los encabezados que el generador de slides dibuja con
// id (slidelang/internal/generator/data, convertElement): los de cada lámina
// y los de una columna de grid, a cualquier profundidad de grids. No baja a
// un bloque :::, que el generador dibuja desde su Content.
func slideHeadings(doc *ast.AST, heading func(ast.Element)) {
	var walk func([]ast.Element)
	walk = func(elements []ast.Element) {
		for _, el := range elements {
			switch e := el.(type) {
			case *ast.TextElement:
				if e.IsRawHTML && e.Level > 0 {
					heading(e)
				}
			case *ast.HeadingElement:
				heading(e)
			case *ast.GridElement:
				for i := range e.Columns {
					walk(e.Columns[i].Elements)
				}
			}
		}
	}
	for i := range doc.ContentBlocks {
		walk(doc.ContentBlocks[i].Elements)
	}
}

// anchorOwners devuelve, en orden de documento (ast.Walk), los encabezados
// que walkHeadings visita y que traen id, y los objetos etiquetados que xref
// numeró.
func anchorOwners(doc *ast.AST, walkHeadings func(heading func(ast.Element))) []anchorOwner {
	headings := map[ast.Element]bool{}
	walkHeadings(func(el ast.Element) {
		headings[el] = true
	})
	var owners []anchorOwner
	_ = ast.Walk(doc, func(n ast.Node) error {
		switch e := n.(type) {
		case *ast.TextElement:
			if headings[e] {
				if id, ok := anchors.HeadingID(e); ok && id != "" {
					owners = append(owners, anchorOwner{id: id, heading: true, text: e.HeadingSource, pos: e.Position})
				}
			}
		case *ast.HeadingElement:
			if headings[e] && e.Anchor != "" {
				owners = append(owners, anchorOwner{id: e.Anchor, heading: true, text: e.Text, pos: e.Position})
			}
		case *ast.ImageElement:
			owners = appendLabelOwner(owners, e.Label, e.Number, "figure", e.Position)
		case *ast.TableElement:
			owners = appendLabelOwner(owners, e.Label, e.Number, "table", e.Position)
		case *ast.MathElement:
			owners = appendLabelOwner(owners, e.Label, e.Number, "equation", e.Position)
		}
		return nil
	})
	return owners
}

func appendLabelOwner(owners []anchorOwner, label string, number int, kind string, pos diagnostics.Position) []anchorOwner {
	if label == "" || number <= 0 {
		return owners
	}
	return append(owners, anchorOwner{id: xref.AnchorID(label), label: label, kind: kind, pos: pos})
}

func documentAnchorDiagnostics(owners []anchorOwner) []diagnostics.Diagnostic {
	var diags []diagnostics.Diagnostic
	first := map[string]int{}
	for i, o := range owners {
		if o.id == "" {
			diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
				`Label %q has no letter or digit usable in an id (an id keeps only a-z and 0-9, joined by -), so the %s is drawn with id="" and a \ref{%s} links to "#"; change the label: to one with ASCII letters or digits`,
				o.label, o.kind, o.label), o.pos, "linter").WithRuleID("ANCHOR004"))
			continue
		}
		j, seen := first[o.id]
		if !seen {
			first[o.id] = i
			continue
		}
		prev := owners[j]
		var msg, rule string
		switch {
		case o.heading && prev.heading:
			rule = "ANCHOR003"
			msg = fmt.Sprintf(
				`Heading id %q is already the id of %s earlier in the document; the HTML repeats id=%q and a link to #%s reaches that heading, never this one; change one of the id: values so they differ`,
				o.id, headingRef(prev), o.id, o.id)
		case !o.heading && !prev.heading:
			rule = "ANCHOR002"
			msg = fmt.Sprintf(
				`Label %q gives the id %q, the same as label %q earlier in the document; the HTML repeats id=%q and a \ref{%s} reaches the %s labeled %q; change one of the label: values so their ids differ (an id keeps only a-z and 0-9, joined by -)`,
				o.label, o.id, prev.label, o.id, o.label, prev.kind, prev.label)
		case o.heading:
			rule = "ANCHOR001"
			msg = fmt.Sprintf(
				`Heading id %q is also the id of the %s labeled %q earlier in the document; the HTML repeats id=%q and a link to #%s reaches the %s, never this heading; change the heading's id: or the label: so they differ`,
				o.id, prev.kind, prev.label, o.id, o.id, prev.kind)
		default:
			rule = "ANCHOR001"
			msg = fmt.Sprintf(
				`Label %q gives the id %q, which %s earlier in the document already has; the HTML repeats id=%q and a \ref{%s} reaches the heading, not this %s; change the label: or the heading's id: so they differ`,
				o.label, o.id, headingRef(prev), o.id, o.label, o.kind)
		}
		diags = append(diags, diagnostics.NewWarning(msg, o.pos, "linter").WithRuleID(rule))
	}
	return diags
}

// slideAnchorDiagnostics avisa, en SlideLang, de cada etiqueta cuyo id ya
// es el de un encabezado o el de otra etiqueta del deck. Desde que el deck le
// pone id a una figura, una tabla y una ecuación numeradas, esos choques
// repiten el id en el HTML, y un vínculo llega al primero de los dos, como
// en un documento. El aviso va siempre en la etiqueta, porque en un deck es
// lo único que el autor puede cambiar: un encabezado no tiene id: y el suyo
// sale de su texto.
func slideAnchorDiagnostics(owners []anchorOwner) []diagnostics.Diagnostic {
	var diags []diagnostics.Diagnostic
	first := map[string]int{}
	for i, o := range owners {
		if o.id == "" {
			continue
		}
		if _, seen := first[o.id]; !seen {
			first[o.id] = i
		}
	}
	for i, o := range owners {
		if o.heading {
			continue
		}
		if o.id == "" {
			diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
				`Label %q has no letter or digit usable in an id (an id keeps only a-z and 0-9, joined by -), so the deck draws the %s without an id and a \ref{%s} links to "#", which leads to no slide; change the label: to one with ASCII letters or digits`,
				o.label, o.kind, o.label), o.pos, "linter").WithRuleID("ANCHOR004"))
			continue
		}
		j := first[o.id]
		if j == i {
			// Es el primero con ese id; avisa si un encabezado más abajo lo
			// repite.
			for _, later := range owners[i+1:] {
				if later.heading && later.id == o.id {
					diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
						`Label %q gives the id %q, which %s later in the deck also has; the HTML repeats id=%q, so a \ref{%s} reaches this %s, but so does a link to #%s meant for the heading; change the label: so the ids differ`,
						o.label, o.id, headingRef(later), o.id, o.label, o.kind, o.id), o.pos, "linter").WithRuleID("ANCHOR001"))
					break
				}
			}
			continue
		}
		prev := owners[j]
		if prev.heading {
			diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
				`Label %q gives the id %q, which %s earlier in the deck already has; the HTML repeats id=%q and a \ref{%s} reaches that heading, not this %s; change the label: so the ids differ`,
				o.label, o.id, headingRef(prev), o.id, o.label, o.kind), o.pos, "linter").WithRuleID("ANCHOR001"))
			continue
		}
		diags = append(diags, diagnostics.NewWarning(fmt.Sprintf(
			`Label %q gives the id %q, the same as label %q earlier in the deck; the HTML repeats id=%q and a \ref{%s} reaches the %s labeled %q; change one of the label: values so their ids differ (an id keeps only a-z and 0-9, joined by -)`,
			o.label, o.id, prev.label, o.id, o.label, prev.kind, prev.label), o.pos, "linter").WithRuleID("ANCHOR002"))
	}
	return diags
}

// headingRef nombra un encabezado por su texto (`the heading "Intro"`), o
// solo como "a heading" si el AST no lo trae: un encabezado legado que llegó
// por JSON pierde su HeadingSource, y con cualquier --filter el AST pasa por
// JSON.
func headingRef(o anchorOwner) string {
	if o.text == "" {
		return "a heading"
	}
	return fmt.Sprintf("the heading %q", o.text)
}
