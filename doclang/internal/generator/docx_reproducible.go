// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// DOCX reproducible: la misma entrada da los mismos bytes.
//
// docxgo escribe en el orden en que recorre un mapa, que en Go cambia de una
// corrida a otra:
//
//   - los estilos de styles.xml (styleManager.ListStyles recorre
//     map[string]domain.Style),
//   - las relaciones de cada .rels (RelationshipManager.ToXML recorre
//     map[string]*Relationship),
//   - los Override de los encabezados y pies en [Content_Types].xml y el
//     orden de sus partes en el zip (writer/zip.go recorre los mapas de
//     encabezados y pies).
//
// El contenido es el mismo y solo cambia el orden, así que aquí se fija un
// orden con una clave definida (canonicalDOCXPart, docxPartOrder) en vez de
// esperar el arreglo en docxgo. Las entradas del zip no llevan fecha.
// core.xml no lleva fechas: docxgo solo escribe dcterms:created y modified
// si se los dan en los metadatos, y Generate no se los da.

// Las entradas del zip van sin fecha (el cero de time.Time): archive/zip
// escribe entonces la fecha de MS-DOS en cero y ningún campo extra de hora,
// igual en cada corrida, como hasta ahora (es el formato que ya abría Word).
// Una fecha fija le agregaría a cada entrada un campo extra de hora
// universal (0x5455).

// docxPartOrder ordena las partes del zip: [Content_Types].xml primero y
// _rels/.rels después, como las escribe Word, y las demás por nombre.
func docxPartOrder(a, b string) int {
	rank := func(name string) int {
		switch name {
		case "[Content_Types].xml":
			return 0
		case "_rels/.rels":
			return 1
		}
		return 2
	}
	if c := cmp.Compare(rank(a), rank(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

var (
	docxStyleElemRe    = regexp.MustCompile(`(?s)<w:style\b[^>]*?(?:/>|>.*?</w:style>)`)
	docxStyleIDRe      = regexp.MustCompile(`\bw:styleId="([^"]*)"`)
	docxRelElemRe      = regexp.MustCompile(`(?s)<Relationship\b[^>]*?(?:/>|>\s*</Relationship>)`)
	docxRelIDRe        = regexp.MustCompile(`\bId="([^"]*)"`)
	docxCTEntryRe      = regexp.MustCompile(`(?s)<(?:Default|Override)\b[^>]*?(?:/>|>\s*</(?:Default|Override)>)`)
	docxCTExtensionRe  = regexp.MustCompile(`\bExtension="([^"]*)"`)
	docxCTPartNameRe   = regexp.MustCompile(`\bPartName="([^"]*)"`)
	docxRelNumericIDRe = regexp.MustCompile(`^rId(\d+)$`)
)

// canonicalDOCXPart es la parte name con sus elementos en un orden fijo, y
// false si la parte no tiene la forma esperada (se deja como está):
//
//   - styles.xml: los w:style por w:styleId, después de w:docDefaults y
//     w:latentStyles, que se quedan donde están (Word los pide antes de los
//     estilos).
//   - cada .rels: las relaciones por número de rId (rId2 antes que rId10) y
//     las de otra forma después, por Id.
//   - [Content_Types].xml: los Default por extensión y después los
//     Override por nombre de parte.
func canonicalDOCXPart(name string, data []byte) ([]byte, bool) {
	switch {
	case name == "word/styles.xml":
		return sortXMLElements(data, docxStyleElemRe, func(a, b string) int {
			return strings.Compare(openTagAttr(docxStyleIDRe, a), openTagAttr(docxStyleIDRe, b))
		})
	case strings.HasSuffix(name, ".rels"):
		return sortXMLElements(data, docxRelElemRe, func(a, b string) int {
			return compareRelIDs(openTagAttr(docxRelIDRe, a), openTagAttr(docxRelIDRe, b))
		})
	case name == "[Content_Types].xml":
		// Los Default primero y los Override después, aunque vengan
		// mezclados (addContentTypeDefault agrega el de las fuentes
		// incrustadas al final).
		return sortXMLElements(data, docxCTEntryRe, func(a, b string) int {
			da, db := strings.HasPrefix(a, "<Default"), strings.HasPrefix(b, "<Default")
			switch {
			case da && !db:
				return -1
			case db && !da:
				return 1
			case da:
				return strings.Compare(strings.ToLower(openTagAttr(docxCTExtensionRe, a)), strings.ToLower(openTagAttr(docxCTExtensionRe, b)))
			}
			return strings.Compare(openTagAttr(docxCTPartNameRe, a), openTagAttr(docxCTPartNameRe, b))
		})
	}
	return data, true
}

// compareRelIDs ordena rIdN por N y deja después, por texto, los Id que no
// tienen esa forma.
func compareRelIDs(a, b string) int {
	na, oka := relIDNumber(a)
	nb, okb := relIDNumber(b)
	switch {
	case oka && okb:
		if c := cmp.Compare(na, nb); c != 0 {
			return c
		}
	case oka:
		return -1
	case okb:
		return 1
	}
	return strings.Compare(a, b)
}

func relIDNumber(id string) (int, bool) {
	m := docxRelNumericIDRe.FindStringSubmatch(id)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

func openTagAttr(re *regexp.Regexp, elem string) string {
	// Solo la etiqueta de apertura: un atributo de un hijo no cuenta.
	end := strings.IndexByte(elem, '>')
	if end < 0 {
		end = len(elem)
	}
	if m := re.FindStringSubmatch(elem[:end]); m != nil {
		return m[1]
	}
	return ""
}

// sortXMLElements reordena, con un orden estable por cmpElem, los elementos
// de data que encuentra re. Tienen que ir seguidos, con solo espacio en
// blanco entre uno y otro: si hay otra cosa entre ellos (otro elemento,
// texto) no se toca nada y devuelve false. El espacio en blanco que precede
// a cada elemento viaja con él, así que la sangría se conserva.
func sortXMLElements(data []byte, re *regexp.Regexp, cmpElem func(a, b string) int) ([]byte, bool) {
	s := string(data)
	locs := re.FindAllStringIndex(s, -1)
	if len(locs) < 2 {
		return data, true
	}
	type elem struct{ lead, body string }
	elems := make([]elem, len(locs))
	prevEnd := locs[0][0]
	leadStart := len(strings.TrimRight(s[:locs[0][0]], " \t\r\n"))
	for i, loc := range locs {
		if i > 0 {
			gap := s[prevEnd:loc[0]]
			if strings.TrimSpace(gap) != "" {
				return data, false
			}
			elems[i].lead = gap
		} else {
			elems[i].lead = s[leadStart:loc[0]]
		}
		elems[i].body = s[loc[0]:loc[1]]
		prevEnd = loc[1]
	}
	sorted := slices.Clone(elems)
	slices.SortStableFunc(sorted, func(a, b elem) int { return cmpElem(a.body, b.body) })
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:leadStart])
	for i, e := range sorted {
		// Cada posición conserva su espacio en blanco: el elemento que
		// llega a la primera toma el de la primera.
		b.WriteString(elems[i].lead)
		b.WriteString(e.body)
	}
	b.WriteString(s[prevEnd:])
	return []byte(b.String()), true
}
