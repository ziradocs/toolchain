// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"math"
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
	// notice es el aviso de la organización cuando va en su propio renglón,
	// debajo del pie (ver houseChrome.footer).
	notice string
	// noticeAtLeft dice que el texto izquierdo del pie es ese aviso.
	noticeAtLeft bool
	// houseHeaderText y houseFooterText dicen que los textos son los de la
	// organización y no los del documento.
	houseHeaderText, houseFooterText bool
	// ownLogo es el logo del documento que el de la organización tapa: sale
	// si aquel no se puede usar.
	ownLogo *ast.LogoConfig
}

// blockChromes resuelve el encabezado y el pie de cada sección de doc, en
// orden. Un documento sin secciones da uno, el global.
//
// Gana el header_footer_override de la sección, luego
// layout_defaults[blockType] y al final el global. Cada nivel reemplaza al
// anterior entero, sin mezclar campos, como en el HTML.
func blockChromes(doc *ast.AST, hf *ast.HeaderFooterConfig) []blockChrome {
	var global blockChrome
	if hf != nil {
		global = blockChrome{Header: hf.Header, Footer: hf.Footer}
	}
	if doc == nil || len(doc.ContentBlocks) == 0 {
		return []blockChrome{global}
	}
	chromes := make([]blockChrome, len(doc.ContentBlocks))
	for i, block := range doc.ContentBlocks {
		c := global
		if hf != nil {
			if l := hf.LayoutDefaults[block.BlockType]; l != nil {
				c = c.with(l.Header, l.Footer)
			}
		}
		if o := block.HeaderFooterOverride; o != nil {
			c = c.with(o.Header, o.Footer)
		}
		chromes[i] = c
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

// chromePlan es el encabezado y el pie de las secciones que dibujan lo mismo,
// con su logo ya leído (nil si no hay o no se pudo usar) y sus líneas. L es
// el logo de cada backend.
type chromePlan[L comparable] struct {
	blockChrome
	logo                   *L
	headerRule, footerRule chromeRule
}

// chromeSettings es lo que planChromes necesita del documento y del backend.
type chromeSettings struct {
	variables map[string]interface{}
	// legacyHeader y legacyFooter dicen si, sin configuración, se dibuja el
	// encabezado o el pie del tema page-view (solo en PDF).
	legacyHeader, legacyFooter bool
	// logoAlt: el texto alternativo del logo llega al archivo (solo en DOCX),
	// así que dos secciones que difieren en él no comparten encabezado.
	logoAlt bool
	// house es el encabezado y el pie de --house-style, nil sin la opción.
	house *houseChrome
	// warn recibe el aviso de un border: que no se entiende, si no es nil.
	warn func(format string, args ...interface{})
}

// chromeKey es lo que se ve de un encabezado y un pie. Dos secciones con la
// misma clave comparten hoja: no declarar nada, enabled: false y enabled:
// true sin nada que dibujar son lo mismo, igual que un logo que no se pudo
// leer y ninguno. Los campos que ni el PDF ni el DOCX dibujan (height,
// background, exclude_title_slides...) no están.
type chromeKey[L comparable] struct {
	legacyHeader, legacyFooter bool
	header, footer             [3]string
	logo                       L
	hasLogo                    bool
	logoZone                   int
	logoAlt                    string
	number                     string
	numberZone                 int
	numberStyle                string
	headerRule, footerRule     chromeRule
	notice                     string
}

// planChromes agrupa las secciones de doc por el encabezado y el pie que
// dibujan: of dice, por sección, cuál de plans lleva. El 0 es el de la
// primera, que es también el de lo que va antes de ella (el título y el
// índice). load lee un logo; se llama una vez por archivo y alto, y solo con
// los que alguna sección dibuja.
func planChromes[L comparable](doc *ast.AST, hf *ast.HeaderFooterConfig, s chromeSettings, load func(*ast.LogoConfig) *L) (plans []chromePlan[L], of []int) {
	// house: si falta el logo de la organización solo hay un aviso, y si falta
	// el del documento cuenta para FailOnUnavailable. Aunque sean el mismo
	// archivo, el fallo de uno no vale por el del otro.
	type logoKey struct {
		source, height string
		house          bool
	}
	loaded := map[logoKey]*L{}
	loadKey := func(logo *ast.LogoConfig) logoKey {
		return logoKey{logo.Source, logo.Height, s.house.isLogo(logo)}
	}
	loadOnce := func(logo *ast.LogoConfig) *L {
		if resolvesBlank(logo.Source, s.variables) {
			return nil
		}
		l, ok := loaded[loadKey(logo)]
		if !ok {
			l = load(logo)
			loaded[loadKey(logo)] = l
		}
		return l
	}
	warned := map[string]bool{}
	rule := func(kind string, b *ast.BorderConfig) chromeRule {
		r, problems := readChromeRule(b, kind == "footer", s.variables)
		for _, problem := range problems {
			if at := kind + ".border." + problem; s.warn != nil && !warned[at] {
				warned[at] = true
				s.warn("%s — using the default", at)
			}
		}
		return r
	}
	plan := func(c blockChrome) chromePlan[L] {
		p := chromePlan[L]{blockChrome: c}
		if c.Header != nil && c.Header.Enabled {
			p.headerRule = rule("header", c.Header.Border)
		}
		if c.Footer != nil && c.Footer.Enabled {
			p.footerRule = rule("footer", c.Footer.Border)
		}
		if c.Header == nil || !c.Header.Enabled || c.Header.Logo == nil {
			return p
		}
		p.logo = loadOnce(c.Header.Logo)
		if p.logo != nil || !s.house.isLogo(c.Header.Logo) {
			return p
		}
		if c.ownLogo != nil {
			own := *c.Header
			own.Logo = c.ownLogo
			p.Header, p.logo = &own, loadOnce(c.ownLogo)
		}
		if p.logo == nil && drawnTexts(c.Header.Text, s.variables) == [3]string{} {
			p.headerRule = chromeRule{} // sin logo no queda qué subrayar
		}
		return p
	}
	key := func(p chromePlan[L]) chromeKey[L] {
		k := chromeKey[L]{legacyHeader: p.Header == nil && s.legacyHeader, legacyFooter: p.Footer == nil && s.legacyFooter}
		k.headerRule, k.footerRule = p.headerRule, p.footerRule
		k.notice = renderer.ProcessVariables(p.notice, s.variables)
		if h := p.Header; h != nil && h.Enabled {
			k.header = drawnTexts(h.Text, s.variables)
			if p.logo != nil {
				k.logo, k.hasLogo, k.logoZone = *p.logo, true, zoneIndex(h.Logo.Position, zoneLeft)
				if s.logoAlt {
					k.logoAlt = headerLogoAlt(h.Logo, s.variables)
				}
			}
		}
		if f := p.Footer; f != nil && f.Enabled {
			k.footer = drawnTexts(f.Text, s.variables)
			if number := pageNumberFormat(f.PageNumbers, s.variables); number != "" {
				k.number, k.numberZone, k.numberStyle = number, zoneIndex(f.PageNumbers.Position, zoneRight), f.PageNumbers.Style
			}
		}
		return k
	}

	chromes := blockChromes(doc, hf)
	seen := map[chromeKey[L]]int{}
	for _, c := range chromes {
		p := plan(s.house.over(c, s))
		k := key(p)
		i, ok := seen[k]
		if !ok {
			i = len(plans)
			seen[k] = i
			plans = append(plans, p)
		}
		of = append(of, i)
	}
	// Si el global dibuja lo mismo que un grupo, lo representa: un documento
	// cuyos overrides no cambian nada sale igual que sin ellos.
	if hf != nil {
		global := s.house.over(blockChrome{Header: hf.Header, Footer: hf.Footer}, s)
		if h := global.Header; h != nil && h.Enabled && h.Logo != nil {
			l, ok := loaded[loadKey(h.Logo)]
			if l == nil && global.ownLogo != nil && (ok || resolvesBlank(h.Logo.Source, s.variables)) {
				h = &ast.HeaderConfig{Logo: global.ownLogo}
				_, ok = loaded[loadKey(h.Logo)]
			}
			if !ok && !resolvesBlank(h.Logo.Source, s.variables) {
				return plans, of // ninguna sección lo dibuja: no se lee
			}
		}
		p := plan(global)
		if i, ok := seen[key(p)]; ok {
			plans[i] = p
		}
	}
	return plans, of
}

// resolvesBlank dice si s queda vacío al resolver sus {{variables}}.
func resolvesBlank(s string, variables map[string]interface{}) bool {
	return strings.TrimSpace(renderer.ProcessVariables(s, variables)) == ""
}

// drawnTexts son los textos de las tres zonas; uno en blanco cuenta como
// vacío.
func drawnTexts(text *ast.HeaderFooterText, variables map[string]interface{}) [3]string {
	t := zoneTexts(text, variables)
	for i := range t {
		if strings.TrimSpace(t[i]) == "" {
			t[i] = ""
		}
	}
	return t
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

// samplePageNumber es format con cifras de muestra, para medirlo.
func samplePageNumber(format string) string {
	return strings.NewReplacer("{{current}}", "999", "{{total}}", "999").Replace(format)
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

const (
	// zoneFontPx es el tamaño de letra del encabezado, en PDF y DOCX.
	zoneFontPx = pdfChromeFontPx
	// zoneMaxLines es el tope de renglones de una zona: el encabezado va en
	// todas las hojas y su alto se le quita al cuerpo.
	zoneMaxLines = 6
	// zonePadIn es lo que se descuenta del ancho de una zona por el aire a
	// sus lados: el margen de las celdas en DOCX, algo menos en PDF.
	zonePadIn = 0.15
	// zoneCenteredLines es hasta cuántos renglones se acepta por conservar el
	// centro en medio de la hoja.
	zoneCenteredLines = 2
	// zoneSnug es qué tanto de su ancho puede llenar un texto sin quedar
	// justo: el ancho del texto es una estimación.
	zoneSnug = 0.85
	// zoneSampleRunes es cuánto de un texto se mira para repartir. Pasa de
	// sobra de zoneMaxLines renglones a todo lo ancho de la hoja.
	zoneSampleRunes = 2000
)

// splitZones reparte total entre las tres zonas: la izquierda va de 0 a a, el
// centro de a a b y la derecha de b a total. Sin nada en el centro, a == b.
// texts es lo que lleva cada una; el logo ocupa logoW (con su aire) en la
// zona logoZone, o en ninguna si logoW es 0.
//
// Se queda el reparto parejo (defaultSplit) si otro no baja los renglones del
// texto que más ocupa ni evita que uno se recorte o parta una palabra. El otro
// se busca primero con el centro en medio de la hoja; si así alguno pasa de
// zoneCenteredLines, o se recorta o parte una palabra, el centro se corre lo
// necesario para que se lea.
func splitZones(total float64, texts [3]string, logoZone int, logoW float64) (a, b float64) {
	var used [3]bool
	var textW [3]float64
	var wordW [3][]float64
	for i, t := range texts {
		if r := []rune(t); len(r) > zoneSampleRunes {
			t = string(r[:zoneSampleRunes])
		}
		words := strings.Fields(t)
		for _, w := range words {
			wordW[i] = append(wordW[i], textEm(w))
		}
		texts[i] = strings.Join(words, " ")
		textW[i], used[i] = textEm(texts[i]), len(words) > 0
	}
	a, b = defaultSplit(total, used, logoZone, logoW)

	// Lo que se minimiza, en orden: textos recortados, palabras partidas,
	// renglones del que más ocupa, renglones en total, qué tan justo va el más
	// apretado, qué tan lejos del medio queda el centro y, otra vez, la
	// holgura.
	type score [7]float64
	const cut, broken, most, sum, snug, off, fill = 0, 1, 2, 3, 4, 5, 6
	less := func(x, y score, fields int) bool {
		for i := range fields {
			if x[i] != y[i] {
				return x[i] < y[i]
			}
		}
		return false
	}
	// Los mismos anchos salen una y otra vez en la búsqueda.
	type fitKey struct{ zone, em int }
	type fit struct{ lines, broken int }
	fits := map[fitKey]fit{}
	fitOf := func(i int, em float64) fit {
		k := fitKey{i, int(math.Round(em * 1000))}
		f, ok := fits[k]
		if !ok {
			_, f.lines = wrapLines(texts[i], em, zoneMaxLines+1)
			for _, w := range wordW[i] {
				if w > em {
					f.broken++
				}
			}
			fits[k] = f
		}
		return f
	}
	rate := func(a, b float64) (score, bool) {
		var s score
		for i, w := range [3]float64{a, b - a, total - b} {
			logo := 0.0
			if logoW > 0 && i == logoZone {
				logo = logoW
			}
			if w < logo-1e-9 {
				return s, false
			}
			if !used[i] {
				continue
			}
			if i != zoneCenter {
				w -= logo
			}
			em := (w - zonePadIn) * 96 / zoneFontPx
			if em < 1 {
				return s, false
			}
			f := fitOf(i, em)
			if f.lines > zoneMaxLines {
				s[cut]++
			}
			s[broken] += float64(f.broken)
			// Un texto que se recorta cuenta como zoneMaxLines: darle más o
			// menos lugar no cambia eso.
			lines := min(f.lines, zoneMaxLines)
			s[most], s[sum] = max(s[most], float64(lines)), s[sum]+float64(lines)
			s[fill] = max(s[fill], textW[i]/(em*float64(lines)))
		}
		s[snug], s[off] = max(s[fill], zoneSnug), math.Abs((a+b-total)/2)
		return s, true
	}
	even, evenOK := rate(a, b)
	if evenOK && even[most] <= 1 && even[broken] == 0 {
		return a, b
	}
	evenA, evenB := a, b
	best, ok := even, evenOK
	try := func(x, y float64) {
		if s, valid := rate(x, y); valid && (!ok || less(s, best, len(s))) {
			best, ok, a, b = s, true, x, y
		}
	}
	const steps = 200
	switch {
	case a == b: // nada al centro
		if a > 0 && a < total {
			for i := 1; i < steps; i++ {
				try(total*float64(i)/steps, total*float64(i)/steps)
			}
		}
	case a > 0:
		for i := 1; i < steps/2; i++ {
			x := total * float64(i) / steps
			try(x, total-x)
		}
		if !ok || best[cut] > 0 || best[broken] > 0 || best[most] > zoneCenteredLines {
			centered, centeredOK, centeredA, centeredB := best, ok, a, b
			const coarse = steps / 2
			for i := range coarse {
				for j := i + 1; j <= coarse; j++ {
					try(total*float64(i)/coarse, total*float64(j)/coarse)
				}
			}
			if centeredOK && !less(best, centered, sum) {
				best, a, b = centered, centeredA, centeredB
			}
		}
	}
	if evenOK && !less(best, even, sum) {
		best, a, b = even, evenA, evenB
	}
	// Un lado que se recorta de todos modos toma lo que el otro no usa.
	if ok && best[cut] == 1 && a == b && used[zoneLeft] && used[zoneRight] {
		need := func(i int) float64 {
			w := textW[i]/houseFit*zoneFontPx/96 + zonePadIn // con holgura: textEm estima
			if logoW > 0 && logoZone == i {
				w += logoW
			}
			return w
		}
		if left := need(zoneLeft); left < a {
			a = left
		} else if right := need(zoneRight); right < total-a {
			a = total - right
		}
		b = a
	}
	return a, b
}

// splitNotice es splitZones para un pie con el aviso de la organización a la
// izquierda. El aviso suele ser largo y a la derecha solo va el número: sin
// nada al centro, la derecha toma lo que mide y el aviso, el resto.
func splitNotice(total float64, texts [3]string) (a, b float64) {
	if right := textEm(texts[zoneRight])/houseFit*zoneFontPx/96 + zonePadIn; texts[zoneCenter] == "" && texts[zoneRight] != "" && right < total/2 {
		return total - right, total - right
	}
	return splitHouseZones(total, texts, -1, 0)
}

// splitHouseZones es splitZones con la holgura de houseFit, para que reparta con
// los mismos renglones que luego se cuentan.
func splitHouseZones(total float64, texts [3]string, logoZone int, logoW float64) (a, b float64) {
	a, b = splitZones(total*houseFit, texts, logoZone, logoW*houseFit)
	return a / houseFit, b / houseFit
}

// defaultSplit es el reparto parejo: en tercios si hay algo al centro, y por
// mitades si no, más el lugar del logo. Con algo al centro los dos lados
// miden lo mismo, para que quede en medio de la hoja.
func defaultSplit(total float64, text [3]bool, logoZone int, logoW float64) (a, b float64) {
	logoAt := func(z int) float64 {
		if logoW > 0 && z == logoZone {
			return logoW
		}
		return 0
	}
	used := func(z int) bool { return text[z] || logoAt(z) > 0 }
	switch {
	case used(zoneCenter):
		side := 0.0
		for _, z := range []int{zoneLeft, zoneRight} {
			if text[z] {
				side = max(side, total/3, logoAt(z)+total/6)
			} else {
				side = max(side, logoAt(z))
			}
		}
		side = min(side, total/2)
		return side, total - side
	case used(zoneLeft) && used(zoneRight):
		switch {
		case !text[zoneRight]:
			a = total - logoAt(zoneRight)
		case !text[zoneLeft]:
			a = logoAt(zoneLeft)
		default:
			a = (total-logoW)/2 + logoAt(zoneLeft)
		}
		return a, a
	case used(zoneLeft):
		return total, total
	}
	return 0, 0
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

// textWasCut dice si wrapLines recortó s al dar out.
func textWasCut(out, s string) bool {
	return strings.HasSuffix(out, "…") && !strings.HasSuffix(strings.TrimSpace(s), "…")
}
