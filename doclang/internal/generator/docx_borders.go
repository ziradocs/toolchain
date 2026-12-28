// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Bordes de párrafo con aire (w:space) y en el orden del esquema.
//
// docxgo escribe el w:pBdr de un párrafo sin w:space (la distancia entre el
// texto y el borde) y con sus lados en el orden top, bottom, left, right,
// cuando el esquema (CT_PBdr) pide top, left, bottom, right, between, bar.
// setParagraphBorders anota lo que lleva cada juego (el aire de cada lado y,
// si hace falta, un w:between) y finishDOCXPackage lo escribe y ordena los
// lados (fixParagraphBorders).
//
// La anotación va por juego de bordes, no por párrafo: la clave es el
// conjunto de lados con su grosor y su color (docxBorderSetKey), que es lo
// que se puede leer de vuelta en el XML. Dos juegos iguales llevan el mismo
// aire.
//
// Word y LibreOffice juntan en una sola caja los párrafos seguidos con los
// mismos bordes: dibujan w:top sobre el primero, w:bottom bajo el último y,
// entre uno y otro, w:between si lo hay. Un borde que debe salir bajo cada
// párrafo (la regla bajo h1) lleva por eso también un w:between igual.

// docxBorderSides son los lados de w:pBdr en el orden del esquema.
var docxBorderSides = []string{"top", "left", "bottom", "right", "between", "bar"}

// docxMaxBorderSpacePt es el w:space más grande que admite el esquema
// (ST_PointMeasure de un borde de párrafo: 0 a 31 puntos).
const docxMaxBorderSpacePt = 31

// docxBorderSpace es el aire (puntos) de cada lado de un juego de bordes.
type docxBorderSpace map[string]int

// docxBorderFix es lo que fixParagraphBorders le agrega a un juego de bordes:
// el aire de cada lado y, con betweenLikeBottom, un w:between igual al
// w:bottom (docxgo no escribe w:between).
type docxBorderFix struct {
	space             docxBorderSpace
	betweenLikeBottom bool
}

func docxColorHex(c domain.Color) string {
	return fmt.Sprintf("%02X%02X%02X", c.R, c.G, c.B)
}

// docxBorderSetKey es la clave de un juego de bordes: sus lados con grosor
// y color, en el orden del esquema.
func docxBorderSetKey(sides map[string][2]string) string {
	var parts []string
	for _, side := range docxBorderSides {
		if v, ok := sides[side]; ok {
			parts = append(parts, side+":"+v[0]+":"+strings.ToUpper(v[1]))
		}
	}
	return strings.Join(parts, ";")
}

// setParagraphBorders pone los bordes de p y anota lo que fixParagraphBorders
// les agrega (fix).
func (g *DOCXGenerator) setParagraphBorders(p domain.Paragraph, b domain.ParagraphBorders, fix docxBorderFix) error {
	return setBordersWithFix(p, b, fix, &g.borderFixes)
}

// setBordersWithFix es setParagraphBorders con fixes como lugar de la nota:
// el cuerpo o el encabezado y el pie.
func setBordersWithFix(p domain.Paragraph, b domain.ParagraphBorders, fix docxBorderFix, fixes *map[string]docxBorderFix) error {
	if err := p.SetBorders(b); err != nil {
		return err
	}
	sides := map[string][2]string{}
	for side, s := range map[string]domain.BorderStyle{"top": b.Top, "left": b.Left, "bottom": b.Bottom, "right": b.Right} {
		if s.Style != domain.BorderNone {
			sides[side] = [2]string{strconv.Itoa(s.Width), docxColorHex(s.Color)}
		}
	}
	if len(fix.space) == 0 && !fix.betweenLikeBottom {
		return nil
	}
	if *fixes == nil {
		*fixes = map[string]docxBorderFix{}
	}
	(*fixes)[docxBorderSetKey(sides)] = fix
	return nil
}

var (
	docxPBdrRe      = regexp.MustCompile(`(?s)<w:pBdr>(.*?)</w:pBdr>`)
	docxPBdrSideRe  = regexp.MustCompile(`(?s)<w:(top|left|bottom|right|between|bar)\b([^>]*?)(?:/>|>\s*</w:(?:top|left|bottom|right|between|bar)>)`)
	docxBorderSzRe  = regexp.MustCompile(`\bw:sz="([^"]*)"`)
	docxBorderClrRe = regexp.MustCompile(`\bw:color="([^"]*)"`)
)

// fixParagraphBorders ordena los lados de cada w:pBdr de data como pide el
// esquema y les agrega lo anotado (setParagraphBorders): el w:space de cada
// lado y el w:between. Un w:pBdr con otra cosa adentro o con un lado repetido
// se deja como está, con un aviso (warn).
func fixParagraphBorders(data []byte, fixes map[string]docxBorderFix, warn func(string)) []byte {
	s := string(data)
	if !strings.Contains(s, "<w:pBdr>") {
		return data
	}
	return []byte(docxPBdrRe.ReplaceAllStringFunc(s, func(pBdr string) string {
		inner := docxPBdrRe.FindStringSubmatch(pBdr)[1]
		locs := docxPBdrSideRe.FindAllStringSubmatchIndex(inner, -1)
		leaveIt := func(why string) string {
			warn("DOCX: a paragraph border (w:pBdr) " + why + "; it is left as docxgo wrote it, without its spacing or schema order")
			return pBdr
		}
		if len(locs) == 0 {
			if strings.TrimSpace(inner) == "" {
				return pBdr
			}
			return leaveIt("has unexpected content")
		}
		// Cada lado con el espacio en blanco que lo precede; ese espacio se
		// queda en su posición, así que la sangría no cambia.
		type sideElem struct{ lead, name, attrs string }
		elems := make([]sideElem, len(locs))
		sides := map[string][2]string{}
		prev := 0
		for i, l := range locs {
			lead := inner[prev:l[0]]
			if strings.TrimSpace(lead) != "" {
				return leaveIt("has unexpected content")
			}
			e := sideElem{lead: lead, name: inner[l[2]:l[3]], attrs: inner[l[4]:l[5]]}
			if _, dup := sides[e.name]; dup {
				return leaveIt("repeats its " + e.name + " side")
			}
			tag := "<x" + e.attrs + ">"
			sides[e.name] = [2]string{openTagAttr(docxBorderSzRe, tag), openTagAttr(docxBorderClrRe, tag)}
			elems[i] = e
			prev = l[1]
		}
		if strings.TrimSpace(inner[prev:]) != "" {
			return leaveIt("has unexpected content")
		}
		fix := fixes[docxBorderSetKey(sides)]
		changed := false
		sorted := slices.Clone(elems)
		// El w:between va con los atributos del w:bottom, en una posición
		// nueva con la sangría de la última.
		if _, has := sides["between"]; fix.betweenLikeBottom && !has {
			if i := slices.IndexFunc(elems, func(e sideElem) bool { return e.name == "bottom" }); i >= 0 {
				sorted = append(sorted, sideElem{name: "between", attrs: elems[i].attrs})
				elems = append(elems, sideElem{lead: elems[len(elems)-1].lead})
				changed = true
			}
		}
		slices.SortStableFunc(sorted, func(a, b sideElem) int {
			return slices.Index(docxBorderSides, a.name) - slices.Index(docxBorderSides, b.name)
		})
		var b strings.Builder
		b.WriteString("<w:pBdr>")
		for i, e := range sorted {
			attrs := e.attrs
			space, ok := fix.space[e.name]
			if e.name == "between" && !ok {
				space, ok = fix.space["bottom"]
			}
			if ok && !strings.Contains(attrs, "w:space=") {
				attrs += fmt.Sprintf(` w:space="%d"`, space)
				changed = true
			}
			if e.name != elems[i].name {
				changed = true
			}
			b.WriteString(elems[i].lead + "<w:" + e.name + attrs + "></w:" + e.name + ">")
		}
		if !changed {
			return pBdr
		}
		b.WriteString(inner[prev:] + "</w:pBdr>")
		return b.String()
	}))
}

// La regla bajo h1. En el CSS de core:
//
//	h1 {
//	    border-bottom: var(--doclang-h1-border, 3px solid) var(--doclang-h1-border-color, #3498db);
//	    padding-bottom: 0.3em;
//	}
//
// y .doc-title-block .doc-title (el título del bloque de título, también el
// h1 elevado) la quita con border: 0. El DOCX la dibuja en cada Heading1 de
// sección y en cada encabezado de nivel 1 (los h1 del HTML), no en el título
// (renderFrontMatter).
const (
	cssDefaultH1Border      = "3px solid"
	cssDefaultH1BorderColor = "#3498db"
	// cssH1PaddingBottomEm es el padding-bottom de h1 (fijo en el CSS, no
	// es variable del tema), en em del tamaño de h1.
	cssH1PaddingBottomEm = 0.3
)

// docxRule es una regla de párrafo: estilo, grosor en octavos de punto,
// color y aire en puntos. Sz 0 es sin regla.
type docxRule struct {
	Style   domain.BorderLineStyle
	Sz      int
	Color   string
	SpacePt int
}

// themeH1Rule lee la regla bajo h1 de las variables del tema, con los
// respaldos del CSS, para un h1 de h1Pt puntos. Sin regla (none, hidden,
// sin estilo, de grosor 0, transparente, o una declaración que el CSS no
// acepta, que deja el borde en none) devuelve Sz 0.
//
// Una variable con una función (var(), rgb(), calc()) tampoco da regla: el
// CSS la resuelve, pero aquí no se sabe a qué, y una regla con el respaldo
// sería una que el HTML no dibuja.
func themeH1Rule(vars map[string]string, h1Pt float64) docxRule {
	border, ok := themeRuleValue(vars, "--doclang-h1-border", cssDefaultH1Border)
	if !ok {
		return docxRule{}
	}
	colorValue, ok := themeRuleValue(vars, "--doclang-h1-border-color", cssDefaultH1BorderColor)
	if !ok {
		return docxRule{}
	}
	return cssBorderRule(border+" "+colorValue, h1Pt, cssH1PaddingBottomEm*h1Pt)
}

// themeRuleValue es el valor de la variable name como lo usa el var() del
// CSS (themeCSSValue) o su respaldo fallback, y false si la variable trae
// una función que aquí no se resuelve.
func themeRuleValue(vars map[string]string, name, fallback string) (string, bool) {
	if v, ok := themeCSSValue(vars, name); ok {
		return v, true
	}
	if raw, set := vars[name]; set {
		if safe, accepted := renderer.SanitizeCSSCustomProperty(name, raw); accepted && strings.Contains(safe, "(") {
			return "", false
		}
	}
	return fallback, true
}

// cssBorderWidthKeywords son los grosores con nombre de CSS, en px.
var cssBorderWidthKeywords = map[string]float64{"thin": 1, "medium": 3, "thick": 5}

// cssBorderRule lee un border shorthand de CSS (grosor, estilo y color, en
// cualquier orden) como regla de párrafo, con el aire padPt. El color solo
// se lee en hexadecimal (#rgb o #rrggbb), como el resto del DOCX; otro
// color (transparent, un nombre, rgb()) deja la regla fuera. Un valor que el
// CSS no acepta (dos grosores, dos estilos, una palabra desconocida) también.
func cssBorderRule(v string, fontPt, padPt float64) docxRule {
	widthPx := -1.0
	style := ""
	hex := ""
	for _, tok := range strings.Fields(strings.ToLower(v)) {
		switch {
		case cssBorderStyle[tok] != 0 || tok == "none" || tok == "hidden":
			if style != "" {
				return docxRule{}
			}
			style = tok
		case strings.HasPrefix(tok, "#"):
			if hex != "" {
				return docxRule{}
			}
			c, ok := sanitizeThemeColor(tok)
			if !ok {
				return docxRule{}
			}
			hex = c
		default:
			if widthPx >= 0 {
				return docxRule{}
			}
			px, ok := cssBorderWidthPx(tok, fontPt)
			if !ok {
				return docxRule{}
			}
			widthPx = px
		}
	}
	if widthPx < 0 {
		widthPx = cssBorderWidthKeywords["medium"]
	}
	lineStyle, ok := cssBorderStyle[style]
	if !ok || widthPx <= 0 || hex == "" {
		return docxRule{}
	}
	// 1px es 0.75pt, 6 octavos de punto. Word dibuja de 2 a 96 octavos.
	sz := int(math.Round(widthPx * 0.75 * 8))
	sz = min(max(sz, 2), 96)
	return docxRule{Style: lineStyle, Sz: sz, Color: hex, SpacePt: docxBorderSpacePt(padPt)}
}

// cssBorderStyle son los estilos de borde de CSS que dibujan una línea, con
// su equivalente en Word; los de relieve (groove, ridge, inset, outset)
// salen como línea sencilla.
var cssBorderStyle = map[string]domain.BorderLineStyle{
	"solid":  domain.BorderSingle,
	"dashed": domain.BorderDashed,
	"dotted": domain.BorderDotted,
	"double": domain.BorderDouble,
	"groove": domain.BorderSingle,
	"ridge":  domain.BorderSingle,
	"inset":  domain.BorderSingle,
	"outset": domain.BorderSingle,
}

// cssBorderWidthPx es un grosor de borde de CSS en px: una palabra (thin,
// medium, thick), una longitud absoluta o en em del texto (fontPt).
func cssBorderWidthPx(tok string, fontPt float64) (float64, bool) {
	if px, ok := cssBorderWidthKeywords[tok]; ok {
		return px, true
	}
	n, unit, ok := cssNumberUnit(tok)
	if !ok || n < 0 {
		return 0, false
	}
	switch unit {
	case "px":
		return n, true
	case "em":
		return n * fontPt / 0.75, true
	case "rem":
		return n * cssRootFontPt / 0.75, true
	case "":
		return 0, n == 0
	}
	in, err := util.ParseLengthInches(tok)
	if err != nil {
		return 0, false
	}
	return in * 96, true
}

// docxBorderSpacePt es padPt redondeado a puntos enteros dentro de lo que
// admite w:space.
func docxBorderSpacePt(padPt float64) int {
	return min(max(int(math.Round(padPt)), 0), docxMaxBorderSpacePt)
}
