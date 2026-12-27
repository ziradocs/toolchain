// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package inlinelink busca los enlaces `[texto](destino)` y las imágenes
// `![alt](destino)` del Markdown inline, en tiempo lineal. Es la única
// lectura de esa sintaxis en core: la usan el pipeline inline de renderer y
// footnotes, que necesita saber si un `[^x]` cae en un alt o en un destino
// sin depender de renderer.
package inlinelink

import "regexp"

var (
	// inlineLinkPattern e inlineImagePattern reconocen solo la APERTURA
	// ("[texto](" / "![alt](") y no el destino: RE2 no puede exigir
	// paréntesis balanceados, y el patrón completo anterior (`\(([^)]+)\)`)
	// cortaba el destino en el primer ")". Eso dejaba un ")" suelto en el
	// texto de `[x](javascript:alert(1))` y truncaba el href de
	// https://es.wikipedia.org/wiki/Foo_(bar). El destino lo recorre
	// ScanLinkDestination (inline_links.go) (renderer) desde replaceInlineLinks.
	//
	// Los dos quedan como la definición de la apertura: nextOpen la busca
	// sin regex (ejecutado desde cada candidato, el regex volvía a
	// recorrer la etiqueta y "[[[…](b" era cuadrático), y las pruebas
	// comparan su resultado con el de estos patrones.
	inlineLinkPattern = regexp.MustCompile(`\[([^\]]+)\]\(`)
	// inlineImagePattern reconoce ![alt](src) — mismo par corchete+paréntesis
	// que el enlace, con el "!" como único distintivo. Corre ANTES del
	// enlace (ver el comentario grande en su pasada, en renderer/sanitizer.go) precisamente
	// para que un enlace-a-imagen [![alt](img)](url) resuelva bien: una vez
	// que esta pasada reemplaza "![alt](img)" por "<img ...>" (que no
	// contiene "]"), lo que queda es "[<img ...>](url)", que SÍ matchea
	// inlineLinkPattern con linkText="<img ...>". Si el orden fuera al
	// revés, inlineLinkPattern vería primero "[![alt](img)](url)" completo
	// y su grupo linkText ([^\]]+) cortaría en el "]" de "[alt]", matcheando
	// solo "[alt](img)" como si fuera EL link — el "!["/"](url)" sobrantes
	// quedan como texto literal, y el resultado observable es exactamente
	// "!<a href=\"img\">alt</a>(url)" (issue del audit 2026-09-11, F8).
	inlineImagePattern = regexp.MustCompile(`!\[([^\]]*)\]\(`)
)

// Parts son los índices, dentro del texto que sigue al "(", del destino y
// del título de un enlace; TitleStart es -1 si no lleva título. Consumed
// incluye el ")" de cierre. Spaced marca una ruta suelta con espacios (ver
// renderer.ScanLinkDestination).
type Parts struct {
	DestStart, DestEnd   int
	TitleStart, TitleEnd int
	Consumed             int
	Spaced               bool
}

// Scan lee el destino que sigue al "(" de un enlace (ver
// renderer.ScanLinkDestination).
func Scan(s string) (Parts, bool) {
	p, ok := scanLinkParts(s, nil)
	return p.export(), ok
}

func (p linkParts) export() Parts {
	return Parts{
		DestStart: p.destStart, DestEnd: p.destEnd,
		TitleStart: p.titleStart, TitleEnd: p.titleEnd,
		Consumed: p.consumed, Spaced: p.spaced,
	}
}

// Unescape quita la barra invertida de cada escape de puntuación ASCII.
func Unescape(s string) string { return unescapeBackslashes(s) }

// IsPunct dice si c es puntuación ASCII.
func IsPunct(c byte) bool { return isASCIIPunct(c) }

// Finder busca los enlaces, o las imágenes, de un texto; ver linkFinder.
type Finder struct{ f *linkFinder }

// New crea el buscador de text. image busca imágenes en vez de enlaces, y
// escaped dice que text ya pasó por renderer.EscapeHTML.
func New(text string, image, escaped bool) *Finder {
	return &Finder{newLinkFinder(text, image, escaped)}
}

// Find devuelve, desde el byte from, los índices del primer enlace con
// destino válido: [inicio, fin, inicio etiqueta, fin etiqueta, inicio
// destino, fin destino, inicio título, fin título], o nil. Recorrer un texto
// es lineal si cada búsqueda empieza donde terminó la anterior. spaced es
// Parts.Spaced.
func (f *Finder) Find(from int) (loc []int, spaced bool) { return f.f.find(from) }

// Destination lee el destino que sigue al "(" en el byte v de un texto sin
// escapar, como Scan, y con las mismas memorias que Find: leer los de un texto
// de izquierda a derecha es lineal.
func (f *Finder) Destination(v int) (Parts, bool) {
	p, ok := f.f.scanParts(v)
	return p.export(), ok
}

// HasAttrs dice si en p empieza un bloque de atributos {clave=valor}.
func (f *Finder) HasAttrs(p int) bool {
	_, ok := f.f.attrs.blockEnd(p)
	return ok
}
