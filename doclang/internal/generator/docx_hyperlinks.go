// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/xref"
)

// Los links del .docx son hipervínculos de Word: un destino absoluto
// (https:, mailto:…) es un w:hyperlink externo, con su relación en el .rels,
// y uno interno (#ancla) es un w:hyperlink con w:anchor hacia el marcador del
// encabezado, la figura, la tabla o la ecuación cuyo id en el HTML es esa
// ancla. Antes solo se pintaban con el color y el subrayado de un link, sin
// destino: un comentario decía que docxgo no lo soportaba, pero desde v2.x
// NewHyperlinkField + Run.AddField escriben los dos.
//
// Al escribir el documento, docxgo (generateHeadingBookmarks) le pone a cada
// párrafo con estilo Heading* del cuerpo, en orden, un marcador _Toc<n> con
// w:id n desde 0 (en un documento nuevo), y pisa cualquier otro que tenga.
// Así que un link a un encabezado no puede apuntar a un marcador propio:
// apunta al _Toc<n> que le va a tocar a su encabezado, que resolveAnchorLinks
// calcula con la misma regla justo antes de guardar. Un objeto etiquetado no
// es un encabezado, y su párrafo sí conserva el marcador que se le pone con
// SetBookmark: se llama _Lbl<k>, con w:id desde el número de encabezados, así
// que no choca ni con un _Toc<n> ni con su w:id.
// TestDOCXInternalLinksTargetTheirHeading y
// TestDOCXRefsTargetTheirLabeledObject abren el .docx y comprueban que cada
// w:anchor sea el w:bookmarkStart del párrafo correcto: si una versión de
// docxgo cambia la regla, esas pruebas fallan en vez de dejar links rotos.

// docxAnchorLink es un run de la etiqueta de un link interno que espera su
// marcador.
type docxAnchorLink struct {
	run    domain.Run
	anchor string
}

// docxAnchorTarget es el ancla (el id en el HTML) de un párrafo del cuerpo:
// un encabezado, o el párrafo en el que empieza un objeto etiquetado.
type docxAnchorTarget struct {
	para    domain.Paragraph
	anchor  string
	labeled bool
	// nested es un encabezado dentro de un aviso o una cita (docx_box.go):
	// está en una celda, donde docxgo no pone marcadores, así que
	// resolveAnchorLinks le da el suyo.
	nested bool
}

// docxURLScheme reconoce un destino con esquema (RFC 3986). Un destino
// relativo (docs/x.md) no sale como hipervínculo: en Word se resolvería
// contra la carpeta donde se abra el .docx, no contra la del documento.
var docxURLScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// linkRun convierte r, un run de la etiqueta de un link a dest (ya validado
// por docxLinkStyle), en hipervínculo. Un link interno queda pendiente hasta
// resolveAnchorLinks. Una comilla doble va codificada, porque docxgo no la
// acepta. Si rechaza el campo (un run sin relaciones), el run se queda como
// texto con estilo de link.
func (g *DOCXGenerator) linkRun(r domain.Run, dest string) {
	d := strings.TrimSpace(dest)
	if anchor, ok := strings.CutPrefix(d, "#"); ok {
		if anchor != "" {
			g.anchorLinks = append(g.anchorLinks, docxAnchorLink{run: r, anchor: anchor})
		}
		return
	}
	if !docxURLScheme.MatchString(d) || r.Text() == "" && len(r.Breaks()) == 0 {
		return
	}
	if err := r.AddField(docx.NewHyperlinkField(strings.ReplaceAll(d, `"`, "%22"), r.Text())); err != nil {
		g.logger.Debug("DOCX", "link to %q left as styled text: %v", d, err)
	}
}

// recordHeadingAnchor anota el ancla del encabezado que acaba de escribirse
// en p.
func (g *DOCXGenerator) recordHeadingAnchor(p domain.Paragraph, anchor string) {
	if anchor != "" {
		g.anchorTargets = append(g.anchorTargets, docxAnchorTarget{para: p, anchor: anchor})
	}
}

// withLabelAnchor escribe un objeto etiquetado con render y anota su ancla,
// la misma que le da el HTML (xref.AnchorID, solo si xref lo numeró), en el
// párrafo donde empieza: el de la imagen o la ecuación (o el de su marcador
// de no disponible), y en una tabla el primer párrafo de su primera celda.
// Una tabla sin columnas sale solo con su leyenda, y el ancla va en ella.
func (g *DOCXGenerator) withLabelAnchor(doc domain.Document, label string, number int, render func() error) error {
	anchor := ""
	if label != "" && number > 0 {
		anchor = xref.AnchorID(label)
	}
	if anchor == "" {
		return render()
	}
	paragraphs, tables := len(doc.Paragraphs()), len(doc.Tables())
	if err := render(); err != nil {
		return err
	}
	var para domain.Paragraph
	if t := doc.Tables(); len(t) > tables {
		if rows := t[tables].Rows(); len(rows) > 0 {
			if cells := rows[0].Cells(); len(cells) > 0 {
				if ps := cells[0].Paragraphs(); len(ps) > 0 {
					para = ps[0]
				}
			}
		}
	} else if ps := doc.Paragraphs(); len(ps) > paragraphs {
		para = ps[paragraphs]
	}
	if para != nil {
		g.anchorTargets = append(g.anchorTargets, docxAnchorTarget{para: para, anchor: anchor, labeled: true})
	}
	return nil
}

// resolveAnchorLinks le da a cada link interno pendiente el marcador del
// primer encabezado u objeto etiquetado con esa ancla, en orden de documento
// (como un navegador con dos id iguales). Como un navegador, primero se busca
// el ancla tal cual y, si no hay, decodificada (percentDecodeFragment):
// [x](#eq%2Deuler) llega a id="eq-euler", sea encabezado u objeto. Si
// tampoco, la que resulta de derivarla como el id de un encabezado
// (renderer.DeriveAnchor, sobre el ancla decodificada), solo entre los
// encabezados: así [x](#sección-dos), [x](#Seccion-Dos) o
// [x](#secci%C3%B3n-dos), como los escribe un Markdown pensado para GitHub,
// llegan al encabezado "Sección dos" (id seccion-dos). El id de un objeto
// etiquetado no sale de esa regla, sino de xref.AnchorID, así que ahí no se
// pasa a minúsculas ni se translitera, como en el HTML. Un ancla sin destino (un id que no
// existe) se queda como texto con estilo de link, con un aviso: un w:anchor
// sin marcador no lleva a ningún lado. Un objeto etiquetado recibe su
// marcador solo si un link llega a él. Devuelve el primer w:id de marcador que
// queda libre.
func (g *DOCXGenerator) resolveAnchorLinks(doc domain.Document) (nextID int) {
	tocName := map[domain.Paragraph]string{}
	headings := 0
	for _, p := range doc.Paragraphs() {
		styled, ok := p.(interface{ StyleName() string })
		if !ok || !strings.HasPrefix(styled.StyleName(), "Heading") {
			continue
		}
		tocName[p] = fmt.Sprintf("_Toc%d", headings)
		headings++
	}
	// Un encabezado dentro de un aviso o una cita está en una celda: docxgo
	// solo marca los párrafos del cuerpo, así que aquí recibe su _Toc, con
	// los números que siguen a los del cuerpo, aunque ningún vínculo llegue
	// a él (como los del cuerpo).
	for _, t := range g.anchorTargets {
		if !t.nested || t.labeled {
			continue
		}
		if _, done := tocName[t.para]; done {
			continue
		}
		bookmarkable, ok := t.para.(interface{ SetBookmark(id, name string) })
		if !ok {
			continue
		}
		name := fmt.Sprintf("_Toc%d", headings)
		bookmarkable.SetBookmark(fmt.Sprintf("%d", headings), name)
		tocName[t.para] = name
		headings++
	}
	if len(g.anchorLinks) == 0 {
		return headings
	}
	first := map[string]docxAnchorTarget{}
	firstHeading := map[string]docxAnchorTarget{}
	for _, t := range g.anchorTargets {
		if _, ok := tocName[t.para]; !ok && !t.labeled {
			continue
		}
		if _, taken := first[t.anchor]; !taken {
			first[t.anchor] = t
		}
		if _, taken := firstHeading[t.anchor]; !taken && !t.labeled {
			firstHeading[t.anchor] = t
		}
	}
	labelName := map[domain.Paragraph]string{}
	bookmarkOf := func(t docxAnchorTarget) (string, bool) {
		if !t.labeled {
			name, ok := tocName[t.para]
			return name, ok
		}
		if name, ok := labelName[t.para]; ok {
			return name, true
		}
		bookmarkable, ok := t.para.(interface{ SetBookmark(id, name string) })
		if !ok {
			return "", false
		}
		k := len(labelName)
		name := fmt.Sprintf("_Lbl%d", k)
		bookmarkable.SetBookmark(fmt.Sprintf("%d", headings+k), name)
		labelName[t.para] = name
		return name, true
	}
	unresolved := map[string]bool{}
	for _, l := range g.anchorLinks {
		t, ok := first[l.anchor]
		decoded, valid := percentDecodeFragment(l.anchor)
		if !ok && valid && decoded != l.anchor {
			t, ok = first[decoded]
		}
		if !ok {
			if !valid {
				decoded = l.anchor
			}
			t, ok = firstHeading[renderer.DeriveAnchor(decoded)]
		}
		name := ""
		if ok {
			name, ok = bookmarkOf(t)
		}
		if !ok {
			if !unresolved[l.anchor] {
				unresolved[l.anchor] = true
				g.logger.Warn("DOCX: link to #%s left as text: no heading, figure, table or equation has that anchor", l.anchor)
			}
			continue
		}
		if l.run.Text() == "" {
			continue
		}
		if err := l.run.AddField(docx.NewHyperlinkField("#"+name, l.run.Text())); err != nil {
			g.logger.Debug("DOCX", "link to #%s left as styled text: %v", l.anchor, err)
		}
	}
	return headings + len(labelName)
}

// percentDecodeFragment decodifica el fragmento de un vínculo como lo hace
// un navegador antes de buscar el id por segunda vez (HTML, "find a
// potential indicated element"): cada %XX con dos dígitos hexadecimales es
// ese byte, un % que no va seguido de dos dígitos se queda como está, y el
// resultado tiene que ser UTF-8 válido (si no, valid es false y el navegador
// no lo encuentra). Así [x](#eq%2Deuler) y [x](#%65q-euler) llegan a
// id="eq-euler", como en el HTML. url.PathUnescape no servía: rechaza todo
// el fragmento por un % suelto.
func percentDecodeFragment(fragment string) (decoded string, valid bool) {
	if !strings.Contains(fragment, "%") {
		return fragment, true
	}
	var b strings.Builder
	for i := 0; i < len(fragment); i++ {
		if fragment[i] == '%' && i+2 < len(fragment) && isHex(fragment[i+1]) && isHex(fragment[i+2]) {
			b.WriteByte(unhex(fragment[i+1])<<4 | unhex(fragment[i+2]))
			i += 2
			continue
		}
		b.WriteByte(fragment[i])
	}
	out := b.String()
	return out, utf8.ValidString(out)
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c <= 'F':
		return c - 'A' + 10
	default:
		return c - 'a' + 10
	}
}

// docxHeadingTags quita las etiquetas del HTML de un encabezado.
var docxHeadingTags = regexp.MustCompile(`<[^>]+>`)

// headingAnchorFor es el id que el HTML le da al encabezado de content (un
// <hN id="…"> ya renderizado), o el que deriva de su texto si no trae id,
// como addIDsToHeaders en core.
func headingAnchorFor(content, text string) string {
	if m := headingIDPattern.FindStringSubmatch(content); m != nil {
		return m[1]
	}
	return renderer.DeriveAnchor(docxHeadingTags.ReplaceAllString(text, ""))
}
