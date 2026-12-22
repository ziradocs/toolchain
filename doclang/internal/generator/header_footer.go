// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"math"
	"reflect"
	"strings"
	"unicode"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Encabezado y pie por sección, y logo del encabezado: lo que comparten el
// PDF (pdf_margin_boxes.go) y el DOCX (docx_header.go). El HTML los resuelve
// en core (resolveHeaderFooterConfig y renderHeaderLogo de
// core/renderer/document_html.go).

// blockChrome es el encabezado y el pie de una sección. nil es "el documento
// no opina" (el PDF cae entonces a los del tema page-view); uno declarado con
// enabled: false queda como un valor con Enabled en false.
type blockChrome struct {
	Header *ast.HeaderConfig
	Footer *ast.FooterConfig
}

// blockChromes resuelve el encabezado y el pie de cada sección de doc, en
// orden. Un documento sin secciones da uno, el global.
//
// Gana el header_footer_override de la sección, luego
// layout_defaults[blockType] y al final el global. Cada nivel reemplaza al
// anterior entero, sin mezclar campos, como en el HTML.
//
// Los campos que ni el PDF ni el DOCX dibujan (height, background, border,
// exclude_title_slides...) no pasan al resultado: dos secciones que solo
// difieren en ellos llevan el mismo encabezado y no necesitan otra hoja.
func blockChromes(doc *ast.AST, hf *ast.HeaderFooterConfig) []blockChrome {
	resolve := func(block *ast.ContentBlock) blockChrome {
		var c blockChrome
		if hf != nil {
			c = blockChrome{Header: hf.Header, Footer: hf.Footer}
		}
		if block != nil {
			if hf != nil {
				if l := hf.LayoutDefaults[block.BlockType]; l != nil {
					c = c.with(l.Header, l.Footer)
				}
			}
			if o := block.HeaderFooterOverride; o != nil {
				c = c.with(o.Header, o.Footer)
			}
		}
		return blockChrome{Header: drawnHeader(c.Header), Footer: drawnFooter(c.Footer)}
	}
	if doc == nil || len(doc.ContentBlocks) == 0 {
		return []blockChrome{resolve(nil)}
	}
	chromes := make([]blockChrome, len(doc.ContentBlocks))
	for i := range doc.ContentBlocks {
		chromes[i] = resolve(&doc.ContentBlocks[i])
	}
	return chromes
}

func (c blockChrome) with(header *ast.HeaderConfig, footer *ast.FooterConfig) blockChrome {
	if header != nil {
		c.Header = header
	}
	if footer != nil {
		c.Footer = footer
	}
	return c
}

func drawnHeader(h *ast.HeaderConfig) *ast.HeaderConfig {
	if h == nil {
		return nil
	}
	if !h.Enabled {
		return &ast.HeaderConfig{}
	}
	out := &ast.HeaderConfig{Enabled: true, Text: drawnText(h.Text)}
	if h.Logo != nil && strings.TrimSpace(h.Logo.Source) != "" {
		out.Logo = h.Logo
	}
	return out
}

func drawnFooter(f *ast.FooterConfig) *ast.FooterConfig {
	if f == nil {
		return nil
	}
	if !f.Enabled {
		return &ast.FooterConfig{}
	}
	out := &ast.FooterConfig{Enabled: true, Text: drawnText(f.Text)}
	if n := f.PageNumbers; n != nil && n.Enabled {
		out.PageNumbers = &ast.PageNumbersConfig{Enabled: true, Format: n.Format, Position: n.Position, Style: n.Style}
	}
	return out
}

func drawnText(t *ast.HeaderFooterText) *ast.HeaderFooterText {
	if t == nil || *t == (ast.HeaderFooterText{}) {
		return nil
	}
	return t
}

// chromeVariants numera los encabezados distintos de chromes: el resultado
// dice, por sección, cuál lleva. El 0 es el de la primera sección, que es
// también el de lo que va antes de ella (el título y el índice).
func chromeVariants(chromes []blockChrome) (variants []blockChrome, of []int) {
	of = make([]int, len(chromes))
next:
	for i, c := range chromes {
		for v := range variants {
			if reflect.DeepEqual(variants[v], c) {
				of[i] = v
				continue next
			}
		}
		of[i] = len(variants)
		variants = append(variants, c)
	}
	return variants, of
}

// oncePerLogo envuelve load para que un logo que llevan varios encabezados se
// lea, y se reporte si falta, una sola vez.
func oncePerLogo[T any](load func(*ast.LogoConfig) *T) func(*ast.LogoConfig) *T {
	loaded := map[ast.LogoConfig]*T{}
	return func(logo *ast.LogoConfig) *T {
		if logo == nil {
			return nil
		}
		l, ok := loaded[*logo]
		if !ok {
			l = load(logo)
			loaded[*logo] = l
		}
		return l
	}
}

// Tamaño del logo, en pulgadas.
const (
	// headerLogoDefaultIn es el alto de un logo sin height, o con uno que no
	// se entiende (10 mm).
	headerLogoDefaultIn = 10 / 25.4
	// headerLogoMaxIn es el tope de alto (25 mm): más que eso se come la
	// hoja, porque el encabezado empuja al cuerpo en todas las páginas.
	headerLogoMaxIn = 25 / 25.4
	// headerLogoMaxWidthShare es el tope de ancho, en partes del área de
	// texto: deja lugar al texto que va junto al logo.
	headerLogoMaxWidthShare = 0.25
	// headerGapIn es el aire entre el logo y el texto (3 mm).
	headerGapIn = 3 / 25.4
)

// headerLogoSize da el ancho y el alto del logo, en pulgadas: el height del
// autor (con sus {{variables}}) y el ancho que sale de aspect (ancho entre
// alto de la imagen), reducidos sin deformarla si pasan de los topes.
// contentWidthIn es el ancho del área de texto.
func headerLogoSize(logo *ast.LogoConfig, variables map[string]interface{}, aspect, contentWidthIn float64, logger util.Logger) (w, h float64) {
	h = headerLogoDefaultIn
	if declared := strings.TrimSpace(renderer.ProcessVariables(logo.Height, variables)); declared != "" {
		if in, ok := headerLogoHeightIn(declared); ok {
			h = in
		} else {
			logger.Warn("header.logo.height %q is not a length PDF and DOCX understand (cm, mm, in, pt, px, rem) — using the default height", declared)
		}
	}
	return fitInBox(h*aspect, h, contentWidthIn*headerLogoMaxWidthShare, headerLogoMaxIn)
}

// headerLogoHeightIn lee un alto CSS absoluto y positivo. rem y em son los
// 16px del navegador, como en el HTML; un porcentaje no tiene aquí contra qué
// medirse.
func headerLogoHeightIn(v string) (float64, bool) {
	in := 0.0
	if n, unit, ok := cssNumberUnit(v); ok && (unit == "rem" || unit == "em") {
		in = n * 16 / 96
	} else {
		var err error
		if in, err = util.ParseLengthInches(v); err != nil {
			return 0, false
		}
	}
	if math.IsNaN(in) || math.IsInf(in, 0) || in <= 0 {
		return 0, false
	}
	return in, true
}

// headerLogoAlt es el texto alternativo del logo, con el mismo respaldo que
// el HTML.
func headerLogoAlt(logo *ast.LogoConfig, variables map[string]interface{}) string {
	return firstNonBlank(renderer.ProcessVariables(logo.Alt, variables), "Logo")
}

// Zonas del encabezado y el pie, de izquierda a derecha.
const (
	zoneLeft = iota
	zoneCenter
	zoneRight
)

// zoneIndex traduce un position; lo que no se reconoce cae en fallback.
func zoneIndex(position string, fallback int) int {
	switch strings.ToLower(strings.TrimSpace(position)) {
	case "left":
		return zoneLeft
	case "center":
		return zoneCenter
	case "right":
		return zoneRight
	}
	return fallback
}

// zoneTexts son los textos de las tres zonas con sus {{variables}}.
func zoneTexts(text *ast.HeaderFooterText, variables map[string]interface{}) [3]string {
	if text == nil {
		return [3]string{}
	}
	return [3]string{
		renderer.ProcessVariables(text.Left, variables),
		renderer.ProcessVariables(text.Center, variables),
		renderer.ProcessVariables(text.Right, variables),
	}
}

// zoneWidths reparte total entre las tres zonas. text dice cuáles llevan
// texto; el logo ocupa logoW (con su aire) en la zona logoZone, o en ninguna
// si logoW es 0. Una zona sin nada mide 0. Con algo en el centro, los dos
// lados miden lo mismo para que quede centrado en la hoja.
func zoneWidths(total float64, text [3]bool, logoZone int, logoW float64) [3]float64 {
	logoAt := func(z int) float64 {
		if logoW > 0 && z == logoZone {
			return logoW
		}
		return 0
	}
	used := func(z int) bool { return text[z] || logoAt(z) > 0 }

	var w [3]float64
	switch {
	case used(zoneCenter):
		side := 0.0
		for _, z := range []int{zoneLeft, zoneRight} {
			switch {
			case text[z]:
				side = max(side, total/3, logoAt(z)+total/6)
			default:
				side = max(side, logoAt(z))
			}
		}
		w[zoneCenter] = total - 2*side
		for _, z := range []int{zoneLeft, zoneRight} {
			if used(z) {
				w[z] = side
			}
		}
	case used(zoneLeft) && used(zoneRight):
		rest := total - logoW
		switch {
		case text[zoneLeft] && text[zoneRight]:
			w[zoneLeft], w[zoneRight] = rest/2+logoAt(zoneLeft), rest/2+logoAt(zoneRight)
		case text[zoneLeft]:
			w[zoneLeft], w[zoneRight] = rest, logoAt(zoneRight)
		default:
			w[zoneLeft], w[zoneRight] = logoAt(zoneLeft), rest
		}
	case used(zoneLeft):
		w[zoneLeft] = total
	case used(zoneRight):
		w[zoneRight] = total
	}
	return w
}

// textEm estima, con holgura, el ancho de s en veces su tamaño de letra. No
// hay métricas de la fuente del tema, así que sirve para reservar espacio y
// no para acomodar.
func textEm(s string) float64 {
	em := 0.0
	for _, r := range s {
		switch {
		case r >= 0x1100:
			em++
		case strings.ContainsRune("mwMW@%", r):
			em += 0.95
		case unicode.IsUpper(r):
			em += 0.75
		default:
			em += 0.58
		}
	}
	return em
}

// wrapLines cuenta los renglones que ocupa s en widthEm y, si pasan de
// maxLines, devuelve s recortado a los que caben, con puntos suspensivos.
func wrapLines(s string, widthEm float64, maxLines int) (string, int) {
	lines, used := 1, 0.0
	var out strings.Builder
	space := textEm(" ")
	for i, word := range strings.Fields(s) {
		w := textEm(word)
		if i > 0 && used+space+w > widthEm {
			lines, used = lines+1, 0
		}
		if lines > maxLines {
			return strings.TrimRight(out.String(), " ") + "…", maxLines
		}
		if i > 0 {
			out.WriteByte(' ')
			if used > 0 {
				used += space
			}
		}
		// Una palabra más ancha que el renglón se parte.
		for _, r := range word {
			rw := textEm(string(r))
			if used > 0 && used+rw > widthEm {
				lines, used = lines+1, 0
				if lines > maxLines {
					return out.String() + "…", maxLines
				}
			}
			out.WriteRune(r)
			used += rw
		}
	}
	return out.String(), lines
}
