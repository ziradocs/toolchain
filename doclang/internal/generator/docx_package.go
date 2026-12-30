// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// finishDOCXPackage completa el paquete que escribió docxgo con lo que su API
// no deja escribir:
//
//   - El interlineado del cuerpo en w:docDefaults (docxgo lo deja fijo en
//     sencillo y no escribe el interlineado de un estilo).
//   - El índice con un párrafo por entrada (docxgo escribe el resultado de un
//     campo dentro de un solo párrafo; ver renderTOC) y, si el tema lo pide,
//     el salto de página después de él (addTOCPageBreak).
//   - El aire de las imágenes en línea del encabezado (ver
//     zeroInlineImageMargins).
//   - La tabla de fuentes (docxgo la deja fija con Calibri) y, con
//     EmbedFonts, las fuentes incrustadas, su relación, su tipo de contenido
//     y w:embedTrueTypeFonts en settings.xml (ver docx_fonts.go).
//
// Las partes y sus elementos salen en un orden fijo (docx_reproducible.go).
func (g *DOCXGenerator) finishDOCXPackage(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	parts := map[string][]byte{}
	var order []*zip.File
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		parts[f.Name] = b
		order = append(order, f)
	}

	if styles, ok := parts["word/styles.xml"]; ok && g.style.BodyLineTwips > 0 {
		if out, ok := setDefaultLineSpacing(styles, g.style.BodyLineTwips); ok {
			parts["word/styles.xml"] = out
		} else {
			g.logger.Warn("DOCX: styles.xml has no default paragraph spacing to set the body line spacing on")
		}
	}

	if body := g.parseSize(g.style.FontSizeBase); body != docxgoDefaultSize {
		for name, data := range parts {
			if docxRunPart(name) {
				parts[name] = restoreRunSizes(data)
			}
		}
		parts["word/styles.xml"] = restoreStyleSizes(parts["word/styles.xml"], g.styleSizes)
	}

	for name, data := range parts {
		if strings.HasPrefix(name, "word/header") {
			parts[name] = zeroInlineImageMargins(data)
		}
	}

	// El aire y el orden de los bordes de párrafo (docx_borders.go).
	for name, data := range parts {
		if docxRunPart(name) {
			fixes := g.chromeBorderFixes
			if name == "word/document.xml" {
				fixes = g.borderFixes
			}
			parts[name] = fixParagraphBorders(data, fixes, func(msg string) { g.logger.Warn(msg) })
		}
	}

	if len(g.styleLines) > 0 {
		parts["word/styles.xml"] = setStyleLineSpacing(parts["word/styles.xml"], g.styleLines)
	}

	if len(g.tocEntries) > 0 {
		if out, ok := g.expandTOCField(parts["word/document.xml"]); ok {
			parts["word/document.xml"] = out
		} else {
			g.logger.Warn("DOCX: the table of contents field was not found; its entries stay in one paragraph")
		}
	}
	if g.tocBreakAfter {
		if out, ok := addTOCPageBreak(parts["word/document.xml"]); ok {
			parts["word/document.xml"] = out
		} else {
			g.logger.Warn("DOCX: the table of contents field was not found; no page break after it")
		}
	}

	descs := g.buildFontTable(parts, g.opts.EmbedFonts)
	parts["word/fontTable.xml"] = fontTableXML(descs)
	var added []string
	embedded := false
	for _, d := range descs {
		for _, e := range d.embeds {
			if e != nil {
				name := "word/" + e.target
				parts[name] = e.data
				added = append(added, name)
				embedded = true
			}
		}
	}
	if embedded {
		parts["word/_rels/fontTable.xml.rels"] = fontTableRelsXML(descs)
		added = append(added, "word/_rels/fontTable.xml.rels")
		ct, ok := addContentTypeDefault(parts["[Content_Types].xml"], "odttf", "application/vnd.openxmlformats-officedocument.obfuscatedFont")
		if !ok {
			return nil, fmt.Errorf("[Content_Types].xml has no Types element")
		}
		parts["[Content_Types].xml"] = ct
		settings, ok := addEmbedTrueTypeFonts(parts["word/settings.xml"])
		if !ok {
			return nil, fmt.Errorf("word/settings.xml has no settings element")
		}
		parts["word/settings.xml"] = settings
	}

	// Orden fijo de los elementos y de las partes, y entradas sin fecha: la
	// misma entrada da los mismos bytes (ver docx_reproducible.go).
	methods := map[string]uint16{}
	for _, f := range order {
		methods[f.Name] = f.Method
	}
	for _, name := range added {
		methods[name] = zip.Deflate
	}
	names := make([]string, 0, len(methods))
	for name := range methods {
		names = append(names, name)
		if out, ok := canonicalDOCXPart(name, parts[name]); ok {
			parts[name] = out
		} else {
			g.logger.Warn("DOCX: " + name + " has an unexpected shape; its element order is left as docxgo wrote it")
		}
	}
	slices.SortFunc(names, docxPartOrder)

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, name := range names {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: methods[name]})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(parts[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// zeroInlineImageMargins declara en cero el aire alrededor de las imágenes en
// línea de un encabezado (el logo). docxgo no escribe distL ni distR; Word los
// toma como 0, pero LibreOffice les da 1/8 de pulgada y el logo salía corrido
// y recortado contra su celda.
func zeroInlineImageMargins(header []byte) []byte {
	return bytes.ReplaceAll(header, []byte("<wp:inline>"), []byte(`<wp:inline distT="0" distB="0" distL="0" distR="0">`))
}

// docxgoDefaultSize es el tamaño por defecto de docxgo (11pt): un run o un
// estilo de ese tamaño sale sin w:sz.
const docxgoDefaultSize = 22

// docxRunPart dice si la parte name lleva runs del documento.
func docxRunPart(name string) bool {
	base, ok := strings.CutPrefix(name, "word/")
	if !ok || !strings.HasSuffix(base, ".xml") || strings.Contains(base, "/") {
		return false
	}
	return base == "document.xml" || strings.HasPrefix(base, "header") || strings.HasPrefix(base, "footer")
}

// Elementos de w:rPr que van después de w:sz en el esquema: w:sz se
// inserta antes del primero de ellos.
var rPrAfterSizeRe = regexp.MustCompile(`<w:(?:szCs|highlight|u|effect|bdr|shd|fitText|vertAlign|rtl|cs|em|lang|eastAsianLayout|specVanish|oMath)[\s/>]`)

// sizeElements es w:sz y w:szCs a 11pt.
var sizeElements = fmt.Sprintf(`<w:sz w:val="%[1]d"/><w:szCs w:val="%[1]d"/>`, docxgoDefaultSize)

// restoreRunSizes escribe w:sz en los runs que no lo traen. docxgo omite el
// tamaño de un run cuando es 11pt (su tamaño por defecto) y en su modelo un
// run sin tamaño es de 11pt; con docDefaults a 11pt daba lo mismo, pero con
// el cuerpo del tema en docDefaults (applyDocumentStyles) ese run tomaría
// el tamaño del cuerpo o el del estilo de su párrafo.
//
// Los runs que solo arman un campo (w:fldChar, w:instrText) se quedan sin
// tamaño: docxgo los escribe sin w:rPr, sin importar el tamaño del run del
// campo, y Word le da al resultado, al actualizarlo, el formato del código
// del campo. Sin tamaño propio toman el del estilo de su párrafo (el del pie
// para la numeración de página).
func restoreRunSizes(data []byte) []byte {
	s := string(data)
	var b strings.Builder
	for {
		i := strings.Index(s, "<w:r>")
		if i < 0 {
			b.WriteString(s)
			break
		}
		end := strings.Index(s[i:], "</w:r>")
		if end < 0 {
			b.WriteString(s)
			break
		}
		run := s[i : i+end]
		b.WriteString(s[:i])
		b.WriteString(withRunSize(run))
		s = s[i+end:]
	}
	return []byte(b.String())
}

// withRunSize es run (desde <w:r> hasta antes de </w:r>) con w:sz si su
// w:rPr no lo trae.
func withRunSize(run string) string {
	body := strings.TrimLeft(run[len("<w:r>"):], " \t\r\n")
	if !strings.HasPrefix(body, "<w:rPr>") {
		if strings.Contains(body, "<w:fldChar") || strings.Contains(body, "<w:instrText") {
			return run
		}
		return "<w:r><w:rPr>" + sizeElements + "</w:rPr>" + run[len("<w:r>"):]
	}
	start := strings.Index(run, "<w:rPr>") + len("<w:rPr>")
	stop := strings.Index(run, "</w:rPr>")
	if stop < start {
		return run
	}
	rPr := run[start:stop]
	if strings.Contains(rPr, "<w:sz ") || strings.Contains(rPr, "<w:sz>") {
		return run
	}
	at := stop
	if loc := rPrAfterSizeRe.FindStringIndex(rPr); loc != nil {
		at = start + loc[0]
	}
	return run[:at] + sizeElements + run[at:]
}

var (
	styleSpacingRe = regexp.MustCompile(`<w:spacing\b[^>]*?(/?)>`)
	// pPrAfterSpacingRe son los elementos que el esquema pone después de
	// w:spacing dentro de w:pPr.
	pPrAfterSpacingRe = regexp.MustCompile(`<w:(?:ind|contextualSpacing|mirrorIndents|suppressOverlap|jc|textDirection|textAlignment|textboxTightWrap|outlineLvl|divId|cnfStyle|rPr|sectPr|pPrChange)\b|</w:pPr>`)
)

// setStyleLineSpacing pone el interlineado mínimo (twips, lineRule="atLeast")
// en el w:pPr de cada estilo de lines: docxgo no escribe el interlineado de
// un estilo.
func setStyleLineSpacing(styles []byte, lines map[string]int) []byte {
	s := string(styles)
	ids := make([]string, 0, len(lines))
	for id := range lines {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		attrs := fmt.Sprintf(` w:line="%d" w:lineRule="atLeast"`, docxClampLineTwips(lines[id]))
		i := strings.Index(s, `w:styleId="`+id+`"`)
		if i < 0 {
			continue
		}
		end := strings.Index(s[i:], "</w:style>")
		if end < 0 {
			continue
		}
		style := s[i : i+end]
		ps := strings.Index(style, "<w:pPr>")
		pe := strings.Index(style, "</w:pPr>")
		var out string
		switch {
		case ps < 0:
			at := len(style)
			if rs := strings.Index(style, "<w:rPr>"); rs >= 0 {
				at = rs
			}
			out = style[:at] + "<w:pPr><w:spacing" + attrs + "/></w:pPr>" + style[at:]
		default:
			pPr := style[ps:pe]
			if strings.Contains(pPr, " w:line=") {
				continue
			}
			if loc := styleSpacingRe.FindStringSubmatchIndex(pPr); loc != nil {
				at := ps + loc[1] - 1 - (loc[3] - loc[2])
				out = style[:at] + attrs + style[at:]
			} else {
				at := pe
				if loc := pPrAfterSpacingRe.FindStringIndex(pPr); loc != nil {
					at = ps + loc[0]
				}
				out = style[:at] + "<w:spacing" + attrs + "/>" + style[at:]
			}
		}
		s = s[:i] + out + s[i+end:]
	}
	return []byte(s)
}

// restoreStyleSizes escribe w:sz en los estilos a los que applyDocumentStyles
// dio 11pt: docxgo lo omite en un estilo igual que en un run, y el estilo
// tomaría el tamaño del cuerpo.
func restoreStyleSizes(styles []byte, sizes map[string]int) []byte {
	s := string(styles)
	ids := make([]string, 0, len(sizes))
	for id := range sizes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if sizes[id] != docxgoDefaultSize {
			continue
		}
		i := strings.Index(s, `w:styleId="`+id+`"`)
		if i < 0 {
			continue
		}
		end := strings.Index(s[i:], "</w:style>")
		if end < 0 {
			continue
		}
		style := s[i : i+end]
		rs := strings.Index(style, "<w:rPr>")
		re := strings.Index(style, "</w:rPr>")
		var out string
		switch {
		case rs < 0:
			out = style + "<w:rPr>" + sizeElements + "</w:rPr>"
		case strings.Contains(style[rs:re], "<w:sz "):
			continue
		default:
			at := re
			if loc := rPrAfterSizeRe.FindStringIndex(style[rs:re]); loc != nil {
				at = rs + loc[0]
			}
			out = style[:at] + sizeElements + style[at:]
		}
		s = s[:i] + out + s[i+end:]
	}
	return []byte(s)
}

var (
	pPrDefaultRe      = regexp.MustCompile(`(?s)<w:pPrDefault>.*?</w:pPrDefault>`)
	defaultLineAttrRe = regexp.MustCompile(`w:line="\d+" w:lineRule="[A-Za-z]+"`)
)

// setDefaultLineSpacing pone el interlineado del cuerpo (twips, como mínimo)
// en el w:spacing de w:pPrDefault.
func setDefaultLineSpacing(styles []byte, twips int) ([]byte, bool) {
	loc := pPrDefaultRe.FindIndex(styles)
	if loc == nil {
		return nil, false
	}
	block := styles[loc[0]:loc[1]]
	if !defaultLineAttrRe.Match(block) {
		return nil, false
	}
	twips = docxClampLineTwips(twips)
	block = defaultLineAttrRe.ReplaceAll(block, []byte(`w:line="`+strconv.Itoa(twips)+`" w:lineRule="atLeast"`))
	out := append([]byte{}, styles[:loc[0]]...)
	out = append(out, block...)
	return append(out, styles[loc[1]:]...), true
}

// addContentTypeDefault agrega a [Content_Types].xml el tipo de una
// extensión, si no lo tiene.
func addContentTypeDefault(ct []byte, ext, contentType string) ([]byte, bool) {
	if bytes.Contains(ct, []byte(`Extension="`+ext+`"`)) {
		return ct, true
	}
	i := bytes.LastIndex(ct, []byte("</Types>"))
	if i < 0 {
		return nil, false
	}
	def := `  <Default Extension="` + ext + `" ContentType="` + contentType + `"/>` + "\n"
	out := append([]byte{}, ct[:i]...)
	out = append(out, def...)
	return append(out, ct[i:]...), true
}

var (
	settingsOpenRe = regexp.MustCompile(`<w:settings\b[^>]*>`)
	settingsZoomRe = regexp.MustCompile(`(?s)<w:zoom\b[^>]*?(?:/>|>.*?</w:zoom>)`)
)

// addEmbedTrueTypeFonts agrega w:embedTrueTypeFonts a settings.xml, donde lo
// pide el esquema: después de w:zoom (lo único que docxgo escribe antes), o
// de primero si no hay w:zoom.
func addEmbedTrueTypeFonts(settings []byte) ([]byte, bool) {
	if bytes.Contains(settings, []byte("<w:embedTrueTypeFonts")) {
		return settings, true
	}
	at := -1
	if loc := settingsZoomRe.FindIndex(settings); loc != nil {
		at = loc[1]
	} else if loc := settingsOpenRe.FindIndex(settings); loc != nil {
		at = loc[1]
	}
	if at < 0 {
		return nil, false
	}
	out := append([]byte{}, settings[:at]...)
	out = append(out, "\n\t<w:embedTrueTypeFonts/>"...)
	return append(out, settings[at:]...), true
}

// expandTOCField reparte el resultado del campo TOC de document.xml en un
// párrafo por entrada (g.tocEntries), cada uno con el estilo de su nivel
// (TOC1 a TOC6) y el formato del índice del PDF. El campo empieza en el
// primer párrafo y termina en el último, como lo escribe Word.
func (g *DOCXGenerator) expandTOCField(doc []byte) ([]byte, bool) {
	s := string(doc)
	instr := strings.Index(s, "<w:instrText")
	for instr >= 0 && !strings.HasPrefix(strings.TrimSpace(textAfterTag(s[instr:])), "TOC ") {
		next := strings.Index(s[instr+1:], "<w:instrText")
		if next < 0 {
			instr = -1
			break
		}
		instr += 1 + next
	}
	if instr < 0 {
		return nil, false
	}
	pStart := max(strings.LastIndex(s[:instr], "<w:p>"), strings.LastIndex(s[:instr], "<w:p "))
	pEndRel := strings.Index(s[instr:], "</w:p>")
	if pStart < 0 || pEndRel < 0 {
		return nil, false
	}
	pEnd := instr + pEndRel + len("</w:p>")
	para := s[pStart:pEnd]

	sep := strings.Index(para, `w:fldCharType="separate"`)
	end := strings.Index(para, `w:fldCharType="end"`)
	firstRun := strings.Index(para, "<w:r>")
	if sep < 0 || end < sep || firstRun < 0 {
		return nil, false
	}
	sepRunEnd := strings.Index(para[sep:], "</w:r>")
	endRunStart := strings.LastIndex(para[:end], "<w:r>")
	endRunEnd := strings.Index(para[end:], "</w:r>")
	if sepRunEnd < 0 || endRunStart < 0 || endRunEnd < 0 {
		return nil, false
	}
	// Las corridas que abren el campo (inicio, instrucción y separador) y la
	// que lo cierra, tal como las escribió docxgo.
	open := para[firstRun : sep+sepRunEnd+len("</w:r>")]
	closeRun := para[endRunStart : end+endRunEnd+len("</w:r>")]

	var b strings.Builder
	last := len(g.tocEntries) - 1
	for i, e := range g.tocEntries {
		level := min(max(e.Level, 1), 6)
		size := docxHalfPoints(docxTOCLevelSize(level) * g.style.BodySizePt)
		// El interlineado va en el estilo del nivel (applyDocumentStyles), que
		// es lo que Word usa al reconstruir el índice.
		fmt.Fprintf(&b, `<w:p><w:pPr><w:pStyle w:val="%s"/></w:pPr>`, docxTOCStyleID(level))
		if i == 0 {
			b.WriteString(open)
		}
		b.WriteString(`<w:r><w:rPr>`)
		fmt.Fprintf(&b, `<w:rFonts w:ascii="%[1]s" w:hAnsi="%[1]s"/>`, xmlAttrEscape(g.style.FontFamily))
		if level == 1 {
			b.WriteString(`<w:b/>`)
		}
		fmt.Fprintf(&b, `<w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr>`, docxTOCLevelColor(g.style, level), size, size)
		// xml:space="preserve" solo si el texto lo necesita, como docxgo.
		if strings.TrimSpace(e.Title) != e.Title {
			fmt.Fprintf(&b, `<w:t xml:space="preserve">%s</w:t></w:r>`, xmlTextEscape(e.Title))
		} else {
			fmt.Fprintf(&b, `<w:t>%s</w:t></w:r>`, xmlTextEscape(e.Title))
		}
		if i == last {
			b.WriteString(closeRun)
		}
		b.WriteString(`</w:p>`)
	}
	return []byte(s[:pStart] + b.String() + s[pEnd:]), true
}

var (
	// docxParaStartRe es el inicio de un párrafo con su w:pPr y, dentro, los
	// elementos que el esquema pone antes de w:pageBreakBefore.
	docxParaStartRe = regexp.MustCompile(`^<w:p\b[^>]*>\s*<w:pPr>((?:\s*<w:(?:pStyle|keepNext|keepLines)\b[^>]*?(?:/>|>\s*</w:(?:pStyle|keepNext|keepLines)>))*)`)
	docxParaOpenRe  = regexp.MustCompile(`^<w:p\b[^>]*>`)
)

// addTOCPageBreak hace que lo que sigue al índice empiece en una hoja nueva:
// le pone w:pageBreakBefore al primer párrafo con contenido después del campo
// TOC (los párrafos vacíos que haya antes se quedan en la hoja del índice).
// Si ese párrafo ya es un salto de página (el de --page-breaks, cuando la
// primera sección no escribe nada), el salto ya está y no se agrega otro. Si
// lo que sigue no es un párrafo (una tabla), el salto va en un párrafo propio
// justo antes.
func addTOCPageBreak(doc []byte) ([]byte, bool) {
	s := string(doc)
	instr := strings.Index(s, "<w:instrText")
	for instr >= 0 && !strings.HasPrefix(strings.TrimSpace(textAfterTag(s[instr:])), "TOC ") {
		next := strings.Index(s[instr+1:], "<w:instrText")
		if next < 0 {
			return nil, false
		}
		instr += 1 + next
	}
	if instr < 0 {
		return nil, false
	}
	endRel := strings.Index(s[instr:], `w:fldCharType="end"`)
	if endRel < 0 {
		return nil, false
	}
	pEndRel := strings.Index(s[instr+endRel:], "</w:p>")
	if pEndRel < 0 {
		return nil, false
	}
	at := instr + endRel + pEndRel + len("</w:p>")
	for {
		at += len(s[at:]) - len(strings.TrimLeft(s[at:], " \t\r\n"))
		rest := s[at:]
		if strings.HasPrefix(rest, "<w:sectPr") || strings.HasPrefix(rest, "</w:body>") {
			// Nada después del índice.
			return doc, true
		}
		if !docxParaOpenRe.MatchString(rest) {
			return []byte(s[:at] + `<w:p><w:r><w:br w:type="page"/></w:r></w:p>` + s[at:]), true
		}
		end := strings.Index(rest, "</w:p>")
		if end < 0 {
			return nil, false
		}
		para := rest[:end]
		if strings.Contains(para, "<w:pageBreakBefore") ||
			(strings.Contains(para, `w:type="page"`) && !strings.Contains(para, "<w:t")) {
			return doc, true
		}
		if !docxParaHasContent(para) {
			at += end + len("</w:p>")
			continue
		}
		if m := docxParaStartRe.FindStringSubmatchIndex(rest); m != nil {
			return []byte(s[:at+m[1]] + "<w:pageBreakBefore/>" + s[at+m[1]:]), true
		}
		m := docxParaOpenRe.FindStringIndex(rest)
		return []byte(s[:at+m[1]] + "<w:pPr><w:pageBreakBefore/></w:pPr>" + s[at+m[1]:]), true
	}
}

// docxParaHasContent dice si un párrafo (sin su </w:p>) escribe algo: un
// run, un vínculo o un campo.
func docxParaHasContent(para string) bool {
	for _, tag := range []string{"<w:r>", "<w:r ", "<w:hyperlink", "<w:fldSimple", "<w:smartTag", "<w:sdt"} {
		if strings.Contains(para, tag) {
			return true
		}
	}
	return false
}

// textAfterTag es el texto que sigue a la etiqueta de apertura al inicio de
// s (hasta la siguiente etiqueta), sin desescapar.
func textAfterTag(s string) string {
	gt := strings.IndexByte(s, '>')
	if gt < 0 {
		return ""
	}
	rest := s[gt+1:]
	if lt := strings.IndexByte(rest, '<'); lt >= 0 {
		rest = rest[:lt]
	}
	return rest
}

// xmlTextEscape escapa s para el contenido de un elemento XML.
func xmlTextEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
