// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Fuentes del DOCX: la tabla de fuentes (word/fontTable.xml) y, con
// GeneratorOptions.EmbedFonts, las fuentes incrustadas.
//
// docxgo escribe una tabla de fuentes fija con Calibri, aunque el documento
// use otras. Aquí se reescribe con cada fuente que nombra el paquete, y cada
// una se describe para que Word elija una sustituta parecida cuando no la
// tiene: w:family (roman, swiss, modern...) y w:pitch salen de la familia
// genérica de su pila CSS (serif, sans-serif, monospace) y w:altName de la
// siguiente familia concreta de esa pila. Una fuente incrustada se describe
// además con los datos de su archivo (panose, w:sig).
//
// Incrustar (ECMA-376 Parte 1, §17.8.1 y §17.8.3.3):
//
//   - Solo las caras que el documento usa (regular, negrita, cursiva,
//     negrita cursiva), según los runs con texto del documento, el
//     encabezado, el pie y las listas, con el formato que heredan de sus
//     estilos (docxUsedFaces).
//   - Los archivos se buscan con fontconfig (fc-list) al generar. Una cara
//     que no está, o una fuente que no se puede incrustar (contornos CFF,
//     fuente variable, colección .ttc, licencia que no permite incrustarla),
//     no detiene el build: se avisa y la fuente queda descrita.
//   - Cada cara va en word/fonts/fontN.odttf, ofuscada con una clave (un
//     GUID) que va en el w:embed* de fontTable.xml: los 32 primeros bytes
//     del archivo con XOR contra los 16 bytes de la clave en orden inverso.
//     La clave sale del hash del archivo, así que el mismo build da el mismo
//     DOCX.
//   - settings.xml lleva w:embedTrueTypeFonts, que le dice a Word que
//     conserve las fuentes incrustadas al guardar.
//
// No se hace subconjunto: cada cara va completa.

// docxFace es una de las cuatro caras que Word incrusta por fuente.
type docxFace int

const (
	faceRegular docxFace = iota
	faceBold
	faceItalic
	faceBoldItalic
)

var docxFaceNames = [4]string{"regular", "bold", "italic", "bold italic"}

// docxFaceElements son los elementos de fontTable.xml de cada cara, en el
// orden del esquema.
var docxFaceElements = [4]string{"w:embedRegular", "w:embedBold", "w:embedItalic", "w:embedBoldItalic"}

func faceOf(bold, italic bool) docxFace {
	switch {
	case bold && italic:
		return faceBoldItalic
	case bold:
		return faceBold
	case italic:
		return faceItalic
	}
	return faceRegular
}

// ---------------------------------------------------------------------------
// Qué fuentes y qué caras usa el paquete

// docxRunFormat es el formato de un run o de un estilo: la fuente y, si lo
// fija, la negrita y la cursiva.
type docxRunFormat struct {
	font         string
	bold, italic *bool
}

// merge completa f con lo que f no fija y base sí.
func (f docxRunFormat) merge(base docxRunFormat) docxRunFormat {
	if f.font == "" {
		f.font = base.font
	}
	if f.bold == nil {
		f.bold = base.bold
	}
	if f.italic == nil {
		f.italic = base.italic
	}
	return f
}

type docxStyleDef struct {
	basedOn string
	format  docxRunFormat
}

// docxStyleTable son los estilos de styles.xml y el formato por defecto.
type docxStyleTable struct {
	defaults docxRunFormat
	styles   map[string]docxStyleDef
}

// resolve es el formato del estilo id con el de sus estilos base.
func (t docxStyleTable) resolve(id string) docxRunFormat {
	var f docxRunFormat
	for depth := 0; id != "" && depth < 16; depth++ {
		def, ok := t.styles[id]
		if !ok {
			break
		}
		f = f.merge(def.format)
		id = def.basedOn
	}
	return f
}

func xmlAttr(se xml.StartElement, local string) (string, bool) {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

// onOff lee un w:b o w:i: sin w:val o con true/1/on es sí.
func onOff(se xml.StartElement) *bool {
	v, ok := xmlAttr(se, "val")
	b := !ok || v == "true" || v == "1" || v == "on"
	return &b
}

// readRunFormat aplica a f el elemento se de un w:rPr.
func readRunFormat(f *docxRunFormat, se xml.StartElement) {
	switch se.Name.Local {
	case "rFonts":
		if v, ok := xmlAttr(se, "ascii"); ok && v != "" {
			f.font = v
		} else if v, ok := xmlAttr(se, "hAnsi"); ok && v != "" {
			f.font = v
		}
	case "b":
		f.bold = onOff(se)
	case "i":
		f.italic = onOff(se)
	}
}

// parseDOCXStyles lee de styles.xml el formato por defecto y el de cada
// estilo.
func parseDOCXStyles(data []byte) docxStyleTable {
	t := docxStyleTable{styles: map[string]docxStyleDef{}}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		stack   []string
		cur     *docxStyleDef
		curID   string
		inDefRP bool
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch e := tok.(type) {
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, e.Name.Local)
			switch {
			case e.Name.Local == "rPrDefault":
				inDefRP = true
			case e.Name.Local == "style":
				curID, _ = xmlAttr(e, "styleId")
				cur = &docxStyleDef{}
			case e.Name.Local == "basedOn" && cur != nil:
				cur.basedOn, _ = xmlAttr(e, "val")
			case parent == "rPr" && inDefRP:
				readRunFormat(&t.defaults, e)
			case parent == "rPr" && cur != nil:
				readRunFormat(&cur.format, e)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			switch e.Name.Local {
			case "rPrDefault":
				inDefRP = false
			case "style":
				if cur != nil && curID != "" {
					t.styles[curID] = *cur
				}
				cur, curID = nil, ""
			}
		}
	}
	return t
}

// docxFontUse son las fuentes que nombra el paquete y las caras de cada una
// que lleva texto.
type docxFontUse struct {
	named map[string]bool
	faces map[string]*[4]bool
}

func (u *docxFontUse) name(font string) {
	if font != "" {
		u.named[font] = true
	}
}

func (u *docxFontUse) use(font string, face docxFace) {
	if font == "" {
		return
	}
	u.name(font)
	f, ok := u.faces[font]
	if !ok {
		f = &[4]bool{}
		u.faces[font] = f
	}
	f[face] = true
}

// sortedNames son las fuentes nombradas en orden alfabético (el orden de
// fontTable.xml y de las partes de fuentes, para que el DOCX no cambie entre
// builds).
func (u *docxFontUse) sortedNames() []string {
	names := make([]string, 0, len(u.named))
	for n := range u.named {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// docxUsedFaces recorre las partes del paquete: anota toda fuente que
// aparezca en un w:rFonts y, por cada run con texto (w:t) del documento, el
// encabezado y el pie, la cara que usa con lo que hereda de su estilo de
// carácter, del estilo de su párrafo y de docDefaults. Los marcadores de
// lista (numbering.xml) usan la cara de su propio w:rPr.
func docxUsedFaces(parts map[string][]byte) *docxFontUse {
	u := &docxFontUse{named: map[string]bool{}, faces: map[string]*[4]bool{}}
	styles := parseDOCXStyles(parts["word/styles.xml"])
	u.name(styles.defaults.font)
	for _, def := range styles.styles {
		u.name(def.format.font)
	}
	for name, data := range parts {
		if !strings.HasPrefix(name, "word/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		base := strings.TrimPrefix(name, "word/")
		switch {
		case base == "document.xml", strings.HasPrefix(base, "header"), strings.HasPrefix(base, "footer"):
			scanRunFaces(data, styles, u)
		case base == "numbering.xml":
			scanNumberingFaces(data, styles, u)
		}
	}
	return u
}

// scanRunFaces anota las caras de los runs con texto de una parte.
func scanRunFaces(data []byte, styles docxStyleTable, u *docxFontUse) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		stack   []string
		pStyles []string // estilo de cada w:p abierto
		run     *docxRunFormat
		rStyle  string
		inText  bool
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch e := tok.(type) {
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			grand := ""
			if len(stack) > 1 {
				grand = stack[len(stack)-2]
			}
			stack = append(stack, e.Name.Local)
			switch {
			case e.Name.Local == "p":
				pStyles = append(pStyles, "")
			case e.Name.Local == "pStyle" && parent == "pPr" && len(pStyles) > 0:
				pStyles[len(pStyles)-1], _ = xmlAttr(e, "val")
			case e.Name.Local == "r":
				run, rStyle = &docxRunFormat{}, ""
			case e.Name.Local == "rStyle" && parent == "rPr" && grand == "r":
				rStyle, _ = xmlAttr(e, "val")
			case parent == "rPr" && grand == "r" && run != nil:
				readRunFormat(run, e)
				if e.Name.Local == "rFonts" {
					for _, a := range e.Attr {
						u.name(a.Value)
					}
				}
			case e.Name.Local == "rFonts":
				for _, a := range e.Attr {
					u.name(a.Value)
				}
			case e.Name.Local == "t" && run != nil:
				inText = true
			}
		case xml.CharData:
			if inText && run != nil && len(bytes.TrimSpace(e)) > 0 {
				pStyle := ""
				if len(pStyles) > 0 {
					pStyle = pStyles[len(pStyles)-1]
				}
				f := run.merge(styles.resolve(rStyle)).merge(styles.resolve(pStyle))
				if pStyle == "" {
					f = f.merge(styles.resolve("Normal"))
				}
				f = f.merge(styles.defaults)
				u.use(f.font, faceOf(f.bold != nil && *f.bold, f.italic != nil && *f.italic))
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			switch e.Name.Local {
			case "t":
				inText = false
			case "r":
				run = nil
			case "p":
				if len(pStyles) > 0 {
					pStyles = pStyles[:len(pStyles)-1]
				}
			}
		}
	}
}

// scanNumberingFaces anota la cara del marcador de cada nivel de lista que
// tiene texto (w:lvlText) y fuente propia.
func scanNumberingFaces(data []byte, styles docxStyleTable, u *docxFontUse) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		stack []string
		lvl   *docxRunFormat
		text  bool
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch e := tok.(type) {
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, e.Name.Local)
			switch {
			case e.Name.Local == "lvl":
				lvl, text = &docxRunFormat{}, false
			case e.Name.Local == "lvlText" && lvl != nil:
				v, _ := xmlAttr(e, "val")
				text = strings.TrimSpace(v) != ""
			case parent == "rPr" && lvl != nil:
				readRunFormat(lvl, e)
			}
			if e.Name.Local == "rFonts" {
				for _, a := range e.Attr {
					u.name(a.Value)
				}
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if e.Name.Local == "lvl" && lvl != nil {
				if text && lvl.font != "" {
					f := lvl.merge(styles.defaults)
					u.use(f.font, faceOf(f.bold != nil && *f.bold, f.italic != nil && *f.italic))
				}
				lvl = nil
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Descripción de cada fuente

// docxFontDesc es la entrada de una fuente en fontTable.xml.
type docxFontDesc struct {
	name    string
	altName string
	panose  string // 20 dígitos hex, "" sin archivo
	family  string // roman, swiss, modern, script, decorative o auto
	pitch   string // variable, fixed o default
	sig     string // atributos de w:sig ya armados, "" sin archivo
	embeds  [4]*docxEmbeddedFace
}

// docxEmbeddedFace es una cara incrustada: su parte y su clave.
type docxEmbeddedFace struct {
	relID  string
	key    string
	target string // fonts/fontN.odttf, relativo a word/
	data   []byte // ya ofuscada
}

// cssGenericWordFamily traduce una familia genérica de CSS a w:family.
var cssGenericWordFamily = map[string]string{
	"serif":         "roman",
	"ui-serif":      "roman",
	"sans-serif":    "swiss",
	"ui-sans-serif": "swiss",
	"system-ui":     "swiss",
	"monospace":     "modern",
	"ui-monospace":  "modern",
	"cursive":       "script",
	"fantasy":       "decorative",
}

// describeFromStack describe la fuente name con la pila CSS stack, si la
// pila la nombra: la familia genérica de la pila y la siguiente familia
// concreta como nombre alterno. false si la pila no la nombra.
func describeFromStack(name, stack string) (docxFontDesc, bool) {
	d := docxFontDesc{name: name, family: "auto", pitch: "variable"}
	found := false
	for _, raw := range splitCSSFamilies(stack) {
		family := strings.TrimSpace(raw)
		if len(family) >= 2 && (family[0] == '\'' || family[0] == '"') && family[len(family)-1] == family[0] {
			family = strings.TrimSpace(family[1 : len(family)-1])
		}
		if !found {
			found = strings.EqualFold(family, name)
			continue
		}
		low := strings.ToLower(family)
		if w, ok := cssGenericWordFamily[low]; ok {
			if d.family == "auto" {
				d.family = w
			}
			continue
		}
		if cssGenericFamily[low] || !themeFontNameRe.MatchString(family) {
			continue
		}
		if d.altName == "" {
			d.altName = family
		}
	}
	if d.family == "modern" {
		d.pitch = "fixed"
	}
	return d, found
}

// describeFont describe name con la primera de las pilas del tema que la
// nombra; sin ninguna, como una fuente de la que no se sabe nada.
func (g *DOCXGenerator) describeFont(name string) docxFontDesc {
	for _, stack := range []string{g.style.BodyFontStack, g.style.HeadingFontStack, g.style.CodeFontStack} {
		if d, ok := describeFromStack(name, stack); ok {
			return d
		}
	}
	// Las fuentes cableadas de los temas embebidos cuya pila no las nombra
	// (el código de professional, "Consolas", sí; el de technical, "Courier
	// New", también): sin pila, solo el nombre.
	return docxFontDesc{name: name, family: "auto", pitch: "default"}
}

// ---------------------------------------------------------------------------
// Archivos de fuente

// docxFontFile es una cara instalada de una familia.
type docxFontFile struct {
	path     string
	weight   int // escala de fontconfig: 80 regular, 200 negrita
	slant    int // 0 recta, 100 cursiva, 110 oblicua
	index    int
	variable bool
}

// docxFontLocator encuentra las caras instaladas de una familia. La
// implementación de producción es fontconfig; las pruebas pasan otra.
type docxFontLocator interface {
	Locate(ctx context.Context, family string) ([]docxFontFile, error)
}

// errNoFontconfig: fc-list no está instalado.
var errNoFontconfig = errors.New("fontconfig (fc-list) is not available")

// fontconfigLocator busca con fc-list, que lista solo las caras cuya
// familia coincide (no cae a otra fuente como fc-match).
type fontconfigLocator struct{}

func (fontconfigLocator) Locate(ctx context.Context, family string) ([]docxFontFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// En un patrón de fontconfig el guion separa el tamaño: va escapado.
	pattern := strings.ReplaceAll(family, "-", `\-`)
	// #nosec G204 -- el patrón es un nombre de familia saneado (letras,
	// dígitos, espacio y guion: themeFontNameRe) y va como argumento, sin
	// shell.
	cmd := exec.CommandContext(ctx, "fc-list", "--format", "%{family}\t%{weight}\t%{slant}\t%{index}\t%{variable}\t%{file}\n", pattern)
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errNoFontconfig
		}
		return nil, err
	}
	var files []docxFontFile
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 {
			continue
		}
		match := false
		for _, name := range strings.Split(f[0], ",") {
			if strings.EqualFold(strings.TrimSpace(name), family) {
				match = true
			}
		}
		if !match {
			continue
		}
		weight, err1 := strconv.Atoi(strings.TrimSpace(f[1]))
		slant, err2 := strconv.Atoi(strings.TrimSpace(f[2]))
		index, err3 := strconv.Atoi(strings.TrimSpace(f[3]))
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		files = append(files, docxFontFile{
			path: f[5], weight: weight, slant: slant, index: index,
			variable: strings.EqualFold(strings.TrimSpace(f[4]), "true"),
		})
	}
	return files, nil
}

// pickFace elige el archivo de una cara: recto o cursivo según la cara, con
// el peso más cercano al de la cara dentro de su rango (de 60 a 105 para la
// regular, de 190 a 210 para la negrita, en la escala de fontconfig). Una
// cara de otro peso (una seminegrita, 180) no sirve de negrita: Word la
// simula a partir de la regular. Se descartan las instancias de una fuente
// variable y las caras de una colección.
func pickFace(files []docxFontFile, face docxFace) (docxFontFile, bool) {
	italic := face == faceItalic || face == faceBoldItalic
	bold := face == faceBold || face == faceBoldItalic
	target, lo, hi := 80, 60, 105
	if bold {
		target, lo, hi = 200, 190, 210
	}
	var best docxFontFile
	found := false
	for _, f := range files {
		if f.variable || f.index != 0 || (f.slant > 0) != italic || f.weight < lo || f.weight > hi {
			continue
		}
		d := abs(f.weight - target)
		if !found || d < abs(best.weight-target) || (d == abs(best.weight-target) && f.path < best.path) {
			best, found = f, true
		}
	}
	return best, found
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// docxMaxFontBytes es el tamaño máximo de un archivo de fuente a incrustar.
const docxMaxFontBytes = 32 << 20

// sfntInfo es lo que se lee de un archivo de fuente.
type sfntInfo struct {
	panose   [10]byte
	familyCl int16
	fixed    bool
	usb      [4]uint32
	csb      [2]uint32
	hasOS2   bool
}

// readSFNT revisa que data sea una fuente TrueType incrustable y lee su
// descripción. El error dice por qué no se incrusta.
func readSFNT(data []byte) (sfntInfo, error) {
	var info sfntInfo
	if len(data) < 12 {
		return info, errors.New("not a font file")
	}
	switch string(data[:4]) {
	case "\x00\x01\x00\x00", "true":
	case "OTTO":
		return info, errors.New("it has CFF (PostScript) outlines and Word embeds TrueType outlines only")
	case "ttcf":
		return info, errors.New("it is a font collection (.ttc)")
	default:
		return info, errors.New("not a TrueType font file")
	}
	n := int(binary.BigEndian.Uint16(data[4:6]))
	if 12+16*n > len(data) {
		return info, errors.New("truncated table directory")
	}
	tables := map[string][]byte{}
	for i := 0; i < n; i++ {
		rec := data[12+16*i:]
		tag := string(rec[:4])
		off := int(binary.BigEndian.Uint32(rec[8:12]))
		length := int(binary.BigEndian.Uint32(rec[12:16]))
		if off < 0 || length < 0 || off+length > len(data) || off+length < off {
			return info, fmt.Errorf("table %q out of bounds", tag)
		}
		tables[tag] = data[off : off+length]
	}
	if _, ok := tables["glyf"]; !ok {
		return info, errors.New("it has no TrueType outlines (glyf)")
	}
	if _, ok := tables["fvar"]; ok {
		return info, errors.New("it is a variable font")
	}
	if os2, ok := tables["OS/2"]; ok && len(os2) >= 78 {
		info.hasOS2 = true
		fsType := binary.BigEndian.Uint16(os2[8:10])
		if fsType&0x000F == 0x0002 {
			return info, errors.New("its license does not allow embedding (OS/2 fsType: restricted)")
		}
		if fsType&0x0200 != 0 {
			return info, errors.New("its license allows embedding bitmaps only (OS/2 fsType)")
		}
		info.familyCl = int16(binary.BigEndian.Uint16(os2[30:32]))
		copy(info.panose[:], os2[32:42])
		for i := range info.usb {
			info.usb[i] = binary.BigEndian.Uint32(os2[42+4*i:])
		}
		version := binary.BigEndian.Uint16(os2[0:2])
		if version >= 1 && len(os2) >= 86 {
			info.csb[0] = binary.BigEndian.Uint32(os2[78:82])
			info.csb[1] = binary.BigEndian.Uint32(os2[82:86])
		}
	}
	if post, ok := tables["post"]; ok && len(post) >= 16 {
		info.fixed = binary.BigEndian.Uint32(post[12:16]) != 0
	}
	return info, nil
}

// describeFromFile completa d con la descripción del archivo: panose, w:sig,
// el paso fijo y, si la pila no dio familia genérica, la que dice el panose.
func describeFromFile(d *docxFontDesc, info sfntInfo) {
	if !info.hasOS2 {
		return
	}
	if info.panose != [10]byte{} {
		d.panose = fmt.Sprintf("%X", info.panose[:])
	}
	d.sig = fmt.Sprintf(`w:usb0="%08X" w:usb1="%08X" w:usb2="%08X" w:usb3="%08X" w:csb0="%08X" w:csb1="%08X"`,
		info.usb[0], info.usb[1], info.usb[2], info.usb[3], info.csb[0], info.csb[1])
	if info.fixed {
		d.pitch = "fixed"
	} else if d.pitch == "default" {
		d.pitch = "variable"
	}
	if d.family == "auto" {
		// Panose de texto latino (bFamilyType 2): bProportion 9 es
		// monoespaciada y bSerifStyle 11 a 13 es sin serifas.
		switch {
		case info.panose[0] == 2 && info.panose[3] == 9:
			d.family = "modern"
		case info.panose[0] == 2 && info.panose[1] >= 11 && info.panose[1] <= 13:
			d.family = "swiss"
		case info.panose[0] == 2 && info.panose[1] >= 2:
			d.family = "roman"
		case info.panose[0] == 3:
			d.family = "script"
		case info.panose[0] == 4:
			d.family = "decorative"
		}
	}
}

// docxFontKey es la clave de ofuscación de un archivo de fuente: un GUID con
// los primeros 16 bytes del SHA-256 del archivo.
func docxFontKey(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("{%X-%X-%X-%X-%X}", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// obfuscateFont ofusca (o deshace la ofuscación de, es la misma operación)
// una fuente con su clave, como pide ECMA-376 Parte 1, §17.8.1: los 32
// primeros bytes del archivo, XOR con los 16 bytes del GUID leídos del
// último al primero (bytes 0 a 15 y luego 16 a 31 contra la misma clave).
func obfuscateFont(data []byte, key string) ([]byte, error) {
	hexKey := strings.NewReplacer("{", "", "}", "", "-", "").Replace(key)
	if len(hexKey) != 32 {
		return nil, fmt.Errorf("invalid font key %q", key)
	}
	var guid [16]byte
	for i := range guid {
		v, err := strconv.ParseUint(hexKey[2*i:2*i+2], 16, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid font key %q", key)
		}
		guid[i] = byte(v)
	}
	if len(data) < 32 {
		return nil, errors.New("font file too short")
	}
	out := bytes.Clone(data)
	for i := 0; i < 32; i++ {
		out[i] ^= guid[15-i%16]
	}
	return out, nil
}

// readFontFile lee un archivo de fuente con tope de tamaño.
func readFontFile(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- ruta que devolvió fontconfig
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, docxMaxFontBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > docxMaxFontBytes {
		return nil, fmt.Errorf("larger than %d MB", docxMaxFontBytes>>20)
	}
	return data, nil
}

// buildFontTable describe cada fuente que nombra el paquete y, con
// embed, incrusta las caras usadas que encuentre.
func (g *DOCXGenerator) buildFontTable(parts map[string][]byte, embed bool) []docxFontDesc {
	use := docxUsedFaces(parts)
	var locator docxFontLocator
	if embed {
		locator = g.opts.fontLocator
		if locator == nil {
			locator = fontconfigLocator{}
		}
	}
	var descs []docxFontDesc
	rel := 0
	noFontconfig := false
	for _, name := range use.sortedNames() {
		d := g.describeFont(name)
		faces := use.faces[name]
		if locator == nil || faces == nil || noFontconfig || !themeFontNameRe.MatchString(name) {
			descs = append(descs, d)
			continue
		}
		files, err := locator.Locate(g.runCtx(), name)
		if errors.Is(err, errNoFontconfig) {
			g.logger.Warn("DOCX: %v; fonts are not embedded, the font table only describes them", err)
			noFontconfig = true
			descs = append(descs, d)
			continue
		}
		if err != nil {
			g.logger.Warn("DOCX: could not look up font %q with fontconfig: %v; it is described but not embedded", name, err)
			descs = append(descs, d)
			continue
		}
		if len(files) > 0 && !slices.ContainsFunc(files, func(f docxFontFile) bool { return !f.variable }) {
			g.logger.Warn("DOCX: font %q is installed only as a variable font, which Word cannot embed; it is described but not embedded (%s)", name, d.substituteHint())
			descs = append(descs, d)
			continue
		}
		var missing []string
		described := false
		for face := faceRegular; face <= faceBoldItalic; face++ {
			if !faces[face] {
				continue
			}
			file, ok := pickFace(files, face)
			if !ok {
				missing = append(missing, docxFaceNames[face])
				continue
			}
			data, err := readFontFile(file.path)
			if err != nil {
				g.logger.Warn("DOCX: font %q (%s): %v; that face is not embedded", name, docxFaceNames[face], err)
				continue
			}
			info, err := readSFNT(data)
			if err != nil {
				g.logger.Warn("DOCX: font %q (%s) is not embedded: %v", name, docxFaceNames[face], err)
				continue
			}
			if !described {
				describeFromFile(&d, info)
				described = true
			}
			key := docxFontKey(data)
			obf, err := obfuscateFont(data, key)
			if err != nil {
				g.logger.Warn("DOCX: font %q (%s) is not embedded: %v", name, docxFaceNames[face], err)
				continue
			}
			rel++
			d.embeds[face] = &docxEmbeddedFace{
				relID:  "rId" + strconv.Itoa(rel),
				key:    key,
				target: "fonts/font" + strconv.Itoa(rel) + ".odttf",
				data:   obf,
			}
		}
		switch {
		case len(missing) > 0 && !described && len(files) == 0:
			g.logger.Warn("DOCX: font %q is not installed (fontconfig does not find it), so it is not embedded; Word will use a font with that name if the reader has one, or a substitute (%s)", name, d.substituteHint())
		case len(missing) > 0:
			g.logger.Warn("DOCX: font %q has no installed %s face, so it is not embedded; Word will simulate it from the embedded faces or use a substitute", name, strings.Join(missing, ", "))
		}
		descs = append(descs, d)
	}
	return descs
}

// substituteHint dice cómo queda descrita una fuente que no se incrusta.
func (d docxFontDesc) substituteHint() string {
	hint := "described as family " + d.family
	if d.altName != "" {
		hint += ", alternate " + d.altName
	}
	return hint
}

// fontTableXML es word/fontTable.xml con las fuentes descs.
func fontTableXML(descs []docxFontDesc) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString(`<w:fonts xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + "\n")
	for _, d := range descs {
		fmt.Fprintf(&b, `  <w:font w:name="%s">`+"\n", xmlAttrEscape(d.name))
		if d.altName != "" {
			fmt.Fprintf(&b, `    <w:altName w:val="%s"/>`+"\n", xmlAttrEscape(d.altName))
		}
		if d.panose != "" {
			fmt.Fprintf(&b, `    <w:panose1 w:val="%s"/>`+"\n", d.panose)
		}
		b.WriteString(`    <w:charset w:val="00"/>` + "\n")
		fmt.Fprintf(&b, `    <w:family w:val="%s"/>`+"\n", d.family)
		fmt.Fprintf(&b, `    <w:pitch w:val="%s"/>`+"\n", d.pitch)
		if d.sig != "" {
			fmt.Fprintf(&b, `    <w:sig %s/>`+"\n", d.sig)
		}
		for face, e := range d.embeds {
			if e != nil {
				fmt.Fprintf(&b, `    <%s r:id="%s" w:fontKey="%s"/>`+"\n", docxFaceElements[face], e.relID, e.key)
			}
		}
		b.WriteString("  </w:font>\n")
	}
	b.WriteString("</w:fonts>")
	return []byte(b.String())
}

// fontTableRelsXML es word/_rels/fontTable.xml.rels con una relación por
// cara incrustada.
func fontTableRelsXML(descs []docxFontDesc) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + "\n")
	for _, d := range descs {
		for _, e := range d.embeds {
			if e != nil {
				fmt.Fprintf(&b, `  <Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/font" Target="%s"/>`+"\n", e.relID, e.target)
			}
		}
	}
	b.WriteString("</Relationships>")
	return []byte(b.String())
}
