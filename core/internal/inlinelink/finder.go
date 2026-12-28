// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inlinelink

import "strings"

// linkParts son los índices, dentro del texto que sigue al "(", del destino
// y del título de un enlace; titleStart es -1 cuando no hay título. spaced
// marca la lectura de compatibilidad (ver ScanLinkDestination).
type linkParts struct {
	destStart, destEnd   int
	titleStart, titleEnd int
	consumed             int
	spaced               bool
}

// scanLinkParts implementa la gramática de ScanLinkDestination sobre s.
// closeAt, si no es nil, devuelve el índice del ")" que balancea los
// paréntesis desde el inicio de s (o -1): lo precalcula linkFinder para que
// la lectura de compatibilidad no recorra la línea entera en cada intento.
func scanLinkParts(s string, closeAt func() int) (linkParts, bool) {
	p, ok := scanCommonMarkLinkParts(s)
	if ok {
		return p, true
	}
	// Lectura de compatibilidad: solo para un destino sin <...>.
	i := skipSpaceTab(s, 0)
	if i < len(s) && s[i] == '<' {
		return p, false
	}
	end := -1
	if closeAt != nil {
		end = closeAt()
	} else {
		end = balancedClose(s)
	}
	if end <= 0 {
		return p, false
	}
	start, stop := i, end
	for stop > start && (s[stop-1] == ' ' || s[stop-1] == '\t') {
		stop--
	}
	return linkParts{destStart: start, destEnd: stop, titleStart: -1, titleEnd: -1, consumed: end + 1, spaced: true}, true
}

// balancedClose devuelve el índice del primer ")" de s que no cierra un "("
// abierto dentro de s, o -1 si antes hay un salto de línea o se acaba s.
func balancedClose(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n', '\r':
			return -1
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// scanCommonMarkLinkParts es la gramática estricta de CommonMark.
func scanCommonMarkLinkParts(s string) (linkParts, bool) {
	p := linkParts{titleStart: -1, titleEnd: -1}
	i := skipSpaceTab(s, 0)
	if i < len(s) && s[i] == '<' {
		j := i + 1
		for ; ; j++ {
			if j >= len(s) {
				return p, false
			}
			c := s[j]
			if c == '\\' && j+1 < len(s) && isASCIIPunct(s[j+1]) {
				j++
				continue
			}
			if c == '\n' || c == '\r' || c == '<' {
				return p, false
			}
			if c == '>' {
				break
			}
		}
		p.destStart, p.destEnd = i+1, j
		i = j + 1
	} else {
		depth := 0
		j := i
	loop:
		for ; j < len(s); j++ {
			c := s[j]
			switch {
			case c == '\\' && j+1 < len(s) && isASCIIPunct(s[j+1]):
				j++
			case c == ' ' || c == '\t':
				break loop
			case c < 0x20 || c == 0x7f:
				return p, false
			case c == '(':
				depth++
			case c == ')':
				if depth == 0 {
					break loop
				}
				depth--
			}
		}
		if j >= len(s) || depth != 0 {
			return p, false
		}
		p.destStart, p.destEnd = i, j
		i = j
	}
	if p.destStart == p.destEnd {
		// "()" no es enlace, como antes; "( )" sí, con destino vacío (como
		// en CommonMark), y el filtro de URLs lo descarta: queda la etiqueta.
		if i == 0 || i >= len(s) || s[i] != ')' {
			return p, false
		}
		p.consumed = i + 1
		return p, true
	}
	k := skipSpaceTab(s, i)
	if k < len(s) && s[k] == ')' {
		p.consumed = k + 1
		return p, true
	}
	if k == i || k >= len(s) {
		return p, false
	}
	closer := s[k]
	switch closer {
	case '"', '\'':
	case '(':
		closer = ')'
	default:
		return p, false
	}
	t := k + 1
	for ; ; t++ {
		if t >= len(s) {
			return p, false
		}
		c := s[t]
		if c == '\\' && t+1 < len(s) && isASCIIPunct(s[t+1]) {
			t++
			continue
		}
		if c == '\n' || c == '\r' || (s[k] == '(' && c == '(') {
			return p, false
		}
		if c == closer {
			break
		}
	}
	p.titleStart, p.titleEnd = k+1, t
	m := skipSpaceTab(s, t+1)
	if m >= len(s) || s[m] != ')' {
		return p, false
	}
	p.consumed = m + 1
	return p, true
}

func skipSpaceTab(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func isASCIIPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// unescapeBackslashes quita la barra invertida de cada escape de puntuación
// ASCII (\" -> "), como CommonMark hace en los títulos.
func unescapeBackslashes(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// escapedLinkView traduce el texto que ve el pipeline inline (ya pasado por
// EscapeHTML, con centinelas "<zdcN/>"/"<zdeN/>" crudos) a la forma que lee
// scanLinkParts: cada &lt; &gt; &quot; &#39; &amp; vuelve a ser su carácter,
// y un "<", ">", "\"" o "'" crudo (solo pueden venir de un centinela o de un
// tag que insertó una pasada anterior) pasa a "a", para que no se lea como
// sintaxis de destino. offsets[k] es el índice en el texto original del byte
// k de la vista; offsets[len(view)] es len(text).
func escapedLinkView(text string) (view string, offsets []int) {
	var b strings.Builder
	b.Grow(len(text))
	offsets = make([]int, 0, len(text)+1)
	for i := 0; i < len(text); {
		c := text[i]
		if c == '&' {
			matched := false
			for _, e := range [...]struct {
				ent string
				ch  byte
			}{{"&lt;", '<'}, {"&gt;", '>'}, {"&quot;", '"'}, {"&#39;", '\''}, {"&amp;", '&'}} {
				if strings.HasPrefix(text[i:], e.ent) {
					b.WriteByte(e.ch)
					offsets = append(offsets, i)
					i += len(e.ent)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		if c == '<' || c == '>' || c == '"' || c == '\'' {
			c = 'a'
		}
		b.WriteByte(c)
		offsets = append(offsets, i)
		i++
	}
	offsets = append(offsets, len(text))
	return b.String(), offsets
}

// linkFinder busca enlaces (o imágenes, con image) en un texto completo, en
// tiempo lineal en el largo del texto, también cuando las aperturas no
// cierran ("[a](b" mil veces en una línea). Es la misma búsqueda que hacía
// el regex de apertura (inlineLinkPattern o inlineImagePattern) desde cada
// candidato seguido de scanLinkParts sobre el resto de la vista, con el
// mismo resultado; lo que cambia es que nada se recorre dos veces:
//
//   - La vista desescapada y sus offsets se arman una sola vez por texto.
//   - La apertura se busca a mano y el "]" que cierra la etiqueta se
//     recuerda: con el regex, "[[[…](b" recorría la etiqueta entera desde
//     cada "[".
//   - Un destino suelto que no cierra deja guardada la región que recorrió
//     (bareRegion), con la profundidad de paréntesis de cada byte y el ")"
//     que balancea desde cada uno. Las aperturas siguientes que caen adentro
//     se resuelven con esa tabla en vez de recorrer la región otra vez.
//   - La lectura de compatibilidad (ruta suelta con espacios) guarda igual
//     su región (looseRegion).
//
// Todo se calcula a medida que hace falta, no al crear el buscador: un
// buscador que encuentra un enlace cerca del principio no paga el resto del
// texto. Las memorias viven en el buscador, así que solo sirven a quien
// recorre un texto con el mismo buscador; FindInlineLinkIndex crea uno por
// llamada (ver su comentario).
//
// Las memorias suponen que las búsquedas avanzan, que es como lo usan
// replaceInlineLinks y hideLinkDestinations (cada find empieza donde terminó
// el enlace anterior). Una búsqueda hacia atrás da el mismo resultado, solo
// que sin aprovecharlas.
type linkFinder struct {
	text    string
	image   bool
	escaped bool
	view    string
	offsets []int // vista -> texto (solo escaped)
	toView  []int // texto -> vista, -1 dentro de una entidad (solo escaped)

	// rbAt es el primer "]" de text desde rbFrom (len(text) si no hay).
	rbFrom, rbAt int
	rbOK         bool

	bare  bareRegion
	loose looseRegion
	attrs attrsScanner

	// steps cuenta los bytes que recorren los escaneos. Solo lo leen las
	// pruebas de escala, que así comparan trabajo y no tiempo.
	steps int
}

func newLinkFinder(text string, image, escaped bool) *linkFinder {
	f := &linkFinder{text: text, image: image, escaped: escaped, view: text}
	if escaped {
		f.view, f.offsets = escapedLinkView(text)
		f.toView = make([]int, len(text)+1)
		for i := range f.toView {
			f.toView[i] = -1
		}
		for k, o := range f.offsets {
			f.toView[o] = k
		}
	}
	f.attrs.text, f.attrs.quote = text, "&quot;"
	return f
}

// nextOpen busca desde search la primera apertura "[etiqueta](" (o
// "![alt](" con image): lo mismo que FindStringSubmatchIndex de
// inlineLinkPattern o inlineImagePattern sobre text[search:], en índices
// absolutos. La etiqueta de un enlace no puede ser vacía; la de una imagen
// sí. Ninguna de las dos lleva "]".
func (f *linkFinder) nextOpen(search int) (start, labelStart, labelEnd, openEnd int, ok bool) {
	t := f.text
	for b := search; b < len(t); {
		k := strings.IndexByte(t[b:], '[')
		f.steps += k + 1
		if k < 0 {
			break
		}
		b += k
		start, labelStart = b, b+1
		b++
		if f.image {
			if start == search || t[start-1] != '!' {
				continue
			}
			start--
		}
		e := f.nextRB(labelStart)
		if e >= len(t) {
			// Sin "]" de aquí en adelante, ninguna apertura posterior cierra.
			break
		}
		if !f.image && e == labelStart {
			continue
		}
		if e+1 < len(t) && t[e+1] == '(' {
			return start, labelStart, e, e + 2, true
		}
	}
	return 0, 0, 0, 0, false
}

// nextRB devuelve el índice del primer "]" de text desde x, o len(text).
func (f *linkFinder) nextRB(x int) int {
	if !f.rbOK || x < f.rbFrom || x > f.rbAt {
		k := strings.IndexByte(f.text[x:], ']')
		if k < 0 {
			f.rbAt = len(f.text)
			f.steps += len(f.text) - x
		} else {
			f.rbAt = x + k
			f.steps += k + 1
		}
		f.rbFrom, f.rbOK = x, true
	}
	return f.rbAt
}

// scanParts es scanLinkParts(f.view[v:], …) con las memorias del buscador.
// Los índices de linkParts son relativos a v, como los de scanLinkParts.
func (f *linkFinder) scanParts(v int) (linkParts, bool) {
	p, ok := f.strictParts(v)
	if ok {
		return p, true
	}
	// Lectura de compatibilidad: solo para un destino sin <...>.
	s := f.view
	i := skipSpaceTab(s, v)
	if i < len(s) && s[i] == '<' {
		return p, false
	}
	end := f.looseClose(v)
	if end <= 0 {
		return p, false
	}
	start, stop := i-v, end
	rel := s[v:]
	for stop > start && (rel[stop-1] == ' ' || rel[stop-1] == '\t') {
		stop--
	}
	return linkParts{destStart: start, destEnd: stop, titleStart: -1, titleEnd: -1, consumed: end + 1, spaced: true}, true
}

// strictParts es scanCommonMarkLinkParts(f.view[v:]). El destino suelto lo
// lee bareEnd; los demás tramos (<...>, el título, los espacios) no hace
// falta guardarlos: cada uno termina, a lo sumo, donde empieza el mismo tramo
// de la apertura siguiente que llega hasta ahí, así que entre todas las
// aperturas de una línea se recorren una vez.
func (f *linkFinder) strictParts(v int) (linkParts, bool) {
	s := f.view
	p := linkParts{titleStart: -1, titleEnd: -1}
	i := skipSpaceTab(s, v)
	f.steps += i - v
	var destStart, destEnd int
	if i < len(s) && s[i] == '<' {
		j := i + 1
		for ; ; j++ {
			if j >= len(s) {
				f.steps += j - i
				return p, false
			}
			c := s[j]
			if c == '\\' && j+1 < len(s) && isASCIIPunct(s[j+1]) {
				j++
				continue
			}
			if c == '\n' || c == '\r' || c == '<' {
				f.steps += j - i
				return p, false
			}
			if c == '>' {
				break
			}
		}
		f.steps += j - i
		destStart, destEnd = i+1, j
		i = j + 1
	} else {
		j, ok := f.bareEnd(i)
		if !ok {
			return p, false
		}
		destStart, destEnd = i, j
		i = j
	}
	p.destStart, p.destEnd = destStart-v, destEnd-v
	if destStart == destEnd {
		// "()" no es enlace, como antes; "( )" sí, con destino vacío.
		if i == v || i >= len(s) || s[i] != ')' {
			return p, false
		}
		p.consumed = i + 1 - v
		return p, true
	}
	k := skipSpaceTab(s, i)
	f.steps += k - i
	if k < len(s) && s[k] == ')' {
		p.consumed = k + 1 - v
		return p, true
	}
	if k == i || k >= len(s) {
		return p, false
	}
	closer := s[k]
	switch closer {
	case '"', '\'':
	case '(':
		closer = ')'
	default:
		return p, false
	}
	t := k + 1
	for ; ; t++ {
		if t >= len(s) {
			f.steps += t - k
			return p, false
		}
		c := s[t]
		if c == '\\' && t+1 < len(s) && isASCIIPunct(s[t+1]) {
			t++
			continue
		}
		if c == '\n' || c == '\r' || (s[k] == '(' && c == '(') {
			f.steps += t - k
			return p, false
		}
		if c == closer {
			break
		}
	}
	f.steps += t - k
	p.titleStart, p.titleEnd = k+1-v, t-v
	m := skipSpaceTab(s, t+1)
	f.steps += m - t
	if m >= len(s) || s[m] != ')' {
		return p, false
	}
	p.consumed = m + 1 - v
	return p, true
}

// bareRegion es un tramo [start, stop) de la vista que recorrió un destino
// suelto sin cerrar: termina en stop, que es un espacio o tab (ws), un
// carácter de control o el final del texto, sin ningún espacio ni control
// antes. depth[k] es la profundidad de paréntesis (sin contar los escapados)
// antes del byte start+k, y closeAt[k] el ")" que balancea desde start+k
// dentro del tramo, o -1.
//
// Una apertura posterior cuyo destino empieza adentro del tramo se detiene
// en el mismo stop o antes, en su closeAt. Los escapes de barra invertida se
// emparejan igual desde las dos: un destino empieza después de "(" o de un
// espacio, que no pueden ser el segundo byte de un escape, así que la
// lectura desde cualquiera de las dos empareja las mismas barras.
type bareRegion struct {
	start, stop int
	ws          bool
	depth       []int
	closeAt     []int
}

// bareEnd lee un destino suelto desde i (el bucle de scanCommonMarkLinkParts)
// y devuelve dónde termina: en un espacio o tab con los paréntesis
// balanceados, o en el ")" que no cierra un "(" abierto adentro.
func (f *linkFinder) bareEnd(i int) (int, bool) {
	r := &f.bare
	if r.depth != nil && i >= r.start && i < r.stop {
		k := i - r.start
		if c := r.closeAt[k]; c >= 0 {
			return c, true
		}
		if r.ws && r.depth[r.stop-r.start] == r.depth[k] {
			return r.stop, true
		}
		return 0, false
	}
	s := f.view
	depth := 0
	j := i
	ws := false
loop:
	for ; j < len(s); j++ {
		c := s[j]
		switch {
		case c == '\\' && j+1 < len(s) && isASCIIPunct(s[j+1]):
			j++
		case c == ' ' || c == '\t':
			ws = true
			break loop
		case c < 0x20 || c == 0x7f:
			break loop
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				f.steps += j - i + 1
				return j, true
			}
			depth--
		}
	}
	if j > len(s) {
		j = len(s)
	}
	f.steps += j - i
	if ws && depth == 0 {
		return j, true
	}
	f.recordBare(i, j, ws)
	return 0, false
}

// recordBare arma la bareRegion [i, stop).
func (f *linkFinder) recordBare(i, stop int, ws bool) {
	s := f.view
	r := &f.bare
	n := stop - i
	r.start, r.stop, r.ws = i, stop, ws
	r.depth = resized(r.depth, n+1)
	r.closeAt = resized(r.closeAt, n+1)
	d := 0
	for k := 0; k < n; k++ {
		r.depth[k] = d
		c := s[i+k]
		if c == '\\' && i+k+1 < len(s) && isASCIIPunct(s[i+k+1]) {
			// El byte escapado no cuenta, y no empieza ningún destino.
			r.depth[k+1] = d
			k++
			continue
		}
		switch c {
		case '(':
			d++
		case ')':
			d--
		}
	}
	r.depth[n] = d
	// closeAt[k]: el primer m > k con depth[m] < depth[k], menos uno, es
	// el ")" que balancea desde k. Pila monótona, como balancedCloses.
	stack := make([]int, 0, 16)
	for k := n; k >= 0; k-- {
		for len(stack) > 0 && r.depth[stack[len(stack)-1]] >= r.depth[k] {
			stack = stack[:len(stack)-1]
		}
		r.closeAt[k] = -1
		if len(stack) > 0 {
			r.closeAt[k] = i + stack[len(stack)-1] - 1
		}
		stack = append(stack, k)
	}
	f.steps += 2 * n
}

// looseRegion es un tramo [start, stop) de la vista que recorrió la lectura
// de compatibilidad sin encontrar el ")" que balancea antes de un salto de
// línea o del final: closes es balancedCloses del tramo (relativo a start).
type looseRegion struct {
	start, stop int
	closes      []int
}

// looseClose es balancedClose(f.view[v:]): el ")" que balancea desde v,
// relativo a v, o -1.
func (f *linkFinder) looseClose(v int) int {
	r := &f.loose
	if r.closes != nil && v >= r.start && v < r.stop {
		k := v - r.start
		if r.closes[k] < 0 {
			return -1
		}
		return r.closes[k] - k
	}
	s := f.view
	depth := 0
	j := v
loop:
	for ; j < len(s); j++ {
		switch s[j] {
		case '\n', '\r':
			break loop
		case '(':
			depth++
		case ')':
			if depth == 0 {
				f.steps += j - v + 1
				return j - v
			}
			depth--
		}
	}
	f.steps += 2 * (j - v)
	r.start, r.stop = v, j
	r.closes = balancedCloses(s[v:j])
	if r.closes == nil {
		r.closes = []int{}
	}
	return -1
}

// resized devuelve s con largo n y en cero, reusando su memoria si alcanza.
func resized[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	s = s[:n]
	clear(s)
	return s
}

// balancedCloses calcula balancedClose para cada posición de s a la vez:
// con P la suma de prefijos ("(" +1, ")" -1), el cierre desde q es el primer
// j > q de su línea con P[j] < P[q], menos uno. Una pila monótona lo da para
// todos los q en un solo recorrido por línea.
func balancedCloses(s string) []int {
	res := make([]int, len(s))
	for i := range res {
		res[i] = -1
	}
	var prefix, stack []int
	for a := 0; a <= len(s); {
		b := a
		for b < len(s) && s[b] != '\n' && s[b] != '\r' {
			b++
		}
		prefix = append(prefix[:0], 0)
		for i := a; i < b; i++ {
			d := 0
			switch s[i] {
			case '(':
				d = 1
			case ')':
				d = -1
			}
			prefix = append(prefix, prefix[len(prefix)-1]+d)
		}
		stack = stack[:0]
		for q := b - a; q >= 0; q-- {
			for len(stack) > 0 && prefix[stack[len(stack)-1]] >= prefix[q] {
				stack = stack[:len(stack)-1]
			}
			if q < b-a && len(stack) > 0 {
				res[a+q] = a + stack[len(stack)-1] - 1
			}
			stack = append(stack, q)
		}
		a = b + 1
	}
	return res
}

// find busca, desde el byte from de text, el primer enlace con destino
// válido y devuelve sus índices absolutos con la forma de
// regexp.FindStringSubmatchIndex: [inicio, fin, inicio etiqueta, fin
// etiqueta, inicio destino, fin destino, inicio título, fin título]. El
// destino va sin <...> ni título; sin título, sus índices son -1. spaced
// marca la lectura de compatibilidad. Una apertura sin destino válido se
// salta y la búsqueda sigue desde el byte siguiente.
func (f *linkFinder) find(from int) (loc []int, spaced bool) {
	search := from
	for search < len(f.text) {
		start, labelStart, labelEnd, openEnd, ok := f.nextOpen(search)
		if !ok {
			return nil, false
		}
		v := openEnd
		if f.escaped {
			v = f.toView[openEnd]
		}
		if v >= 0 {
			parts, ok := f.scanParts(v)
			if ok {
				abs := func(i int) int {
					if f.escaped {
						return f.offsets[v+i]
					}
					return v + i
				}
				out := []int{start, abs(parts.consumed), labelStart, labelEnd, abs(parts.destStart), abs(parts.destEnd), -1, -1}
				if parts.titleStart >= 0 {
					out[6], out[7] = abs(parts.titleStart), abs(parts.titleEnd)
				}
				return out, parts.spaced
			}
		}
		search = start + 1
	}
	return nil, false
}

// attrsScanner dice si en un byte de text empieza un bloque de atributos
// {clave=valor ...} completo, el de inlineAttrsBody: lo mismo que
// regexp.MustCompile(`^` + inlineAttrsBody).MatchString(text[p:]) (con
// quote "&quot;", texto escapado) o su variante con comillas crudas (quote
// `"`), en tiempo lineal sobre todas las consultas de un texto.
//
// Con el regex, cada imagen seguida de "{" recorría lo que quedaba de la
// línea (el valor sin comillas, [^\s}]+, se come todo lo que no sea espacio)
// y "![a](b){a=" repetido era cuadrático. Ningún tramo del bloque lleva "}"
// salvo el cierre, así que un bloque que empieza en p termina en el primer
// "}" después de p. Para todas las consultas que comparten ese "}" se
// resuelve una sola vez, de derecha a izquierda, qué sufijos del tramo son
// una lista de atributos válida (ver fill).
type attrsScanner struct {
	text  string
	quote string

	braceFrom, braceAt int
	braceOK            bool

	// Tramo resuelto: [regStart, regEnd), con regEnd el "}". ok[k]: el
	// sufijo text[regStart+k:regEnd] es (\s*clave=valor)*\s*. nonSpace[k]:
	// el primer byte que no es espacio desde regStart+k (relativo).
	regStart, regEnd int
	ok               []bool
	nonSpace         []int
	scratch          []int
	steps            int
}

// blockEnd devuelve dónde termina (después del "}") el bloque de atributos
// que empieza en p, si lo hay.
func (a *attrsScanner) blockEnd(p int) (int, bool) {
	t := a.text
	if p >= len(t) || t[p] != '{' {
		return 0, false
	}
	x := p + 1
	if !a.braceOK || x < a.braceFrom || x > a.braceAt {
		k := strings.IndexByte(t[x:], '}')
		if k < 0 {
			a.braceAt = len(t)
			a.steps += len(t) - x
		} else {
			a.braceAt = x + k
			a.steps += k + 1
		}
		a.braceFrom, a.braceOK = x, true
	}
	q := a.braceAt
	if q >= len(t) {
		return 0, false
	}
	if a.ok == nil || a.regEnd != q || x < a.regStart {
		a.fill(x, q)
	}
	k := x - a.regStart
	if !a.ok[k] || a.regStart+a.nonSpace[k] >= q {
		// Sin ningún atributo ("{ }") tampoco es un bloque: el regex pide
		// al menos uno.
		return 0, false
	}
	return q + 1, true
}

// fill resuelve el tramo [start, end) de derecha a izquierda. Un sufijo que
// empieza en un espacio vale lo que vale el sufijo siguiente; uno que empieza
// en una letra tiene que empezar con un atributo clave=valor seguido de un
// sufijo válido. La clave ([A-Za-z][\w-]*) termina en el primer byte que no
// es [\w-], que tiene que ser "="; el valor es el tramo entre comillas (quote,
// sin el primer byte de quote adentro) o cualquier corrida no vacía de bytes
// que no son espacio, así que basta saber si alguno de los sufijos que
// empiezan dentro de esa corrida, o justo al final, es válido (nextOK).
func (a *attrsScanner) fill(start, end int) {
	t := a.text
	n := end - start
	a.regStart, a.regEnd = start, end
	a.ok = resized(a.ok, n+1)
	a.nonSpace = resized(a.nonSpace, n+1)
	// scratch guarda, por tramos de n+1: nextOK, nextSpace, keyEnd,
	// nextQuote.
	a.scratch = resized(a.scratch, 4*(n+1))
	nextOK := a.scratch[0 : n+1]
	nextSpace := a.scratch[n+1 : 2*(n+1)]
	keyEnd := a.scratch[2*(n+1) : 3*(n+1)]
	nextQuote := a.scratch[3*(n+1):]
	q0 := a.quote[0]
	a.ok[n] = true
	nextOK[n], nextSpace[n], keyEnd[n], nextQuote[n], a.nonSpace[n] = n, n, n, n, n
	for k := n - 1; k >= 0; k-- {
		c := t[start+k]
		space := c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
		if space {
			nextSpace[k] = k
			a.nonSpace[k] = a.nonSpace[k+1]
		} else {
			nextSpace[k] = nextSpace[k+1]
			a.nonSpace[k] = k
		}
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c == '-' {
			keyEnd[k] = keyEnd[k+1]
		} else {
			keyEnd[k] = k
		}
		if c == q0 {
			nextQuote[k] = k
		} else {
			nextQuote[k] = nextQuote[k+1]
		}
		switch {
		case space:
			a.ok[k] = a.ok[k+1]
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			ke := keyEnd[k+1]
			if ke >= n || t[start+ke] != '=' {
				break
			}
			v := ke + 1
			if v+len(a.quote) <= n && t[start+v:start+v+len(a.quote)] == a.quote {
				x := nextQuote[v+len(a.quote)]
				if x+len(a.quote) <= n && t[start+x:start+x+len(a.quote)] == a.quote && a.ok[x+len(a.quote)] {
					a.ok[k] = true
					break
				}
			}
			if v < n && nextSpace[v] != v && nextOK[v+1] <= nextSpace[v] {
				a.ok[k] = true
			}
		}
		if a.ok[k] {
			nextOK[k] = k
		} else {
			nextOK[k] = nextOK[k+1]
		}
	}
	a.steps += 2 * n
}
