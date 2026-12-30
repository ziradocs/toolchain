// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// Encabezado, pie y portada de una organización (--house-style): se combinan
// con el documento sin tocar su fuente ni su AST. Solo para PDF y DOCX, que
// comparten la combinación en planChromes y la portada en planCover.

// HouseStyle es el JSON de --house-style. El logo y el aviso salen en todas
// las hojas, declare lo que declare el documento; lo demás es lo que se usa
// cuando el documento no lo declara (ver houseChrome). La portada solo sale en
// un documento que le da datos (ver planCover).
type HouseStyle struct {
	Header *HouseHeader `json:"header"`
	Footer *HouseFooter `json:"footer"`
	Cover  *HouseCover  `json:"cover"`
}

// HouseHeader es el encabezado de la organización.
type HouseHeader struct {
	Logo   *ast.LogoConfig       `json:"logo"`
	Text   *ast.HeaderFooterText `json:"text"`
	Border *ast.BorderConfig     `json:"border"`
}

// HouseFooter es el pie de la organización. Notice es el aviso legal o de
// confidencialidad.
type HouseFooter struct {
	Text        *ast.HeaderFooterText `json:"text"`
	Notice      string                `json:"notice"`
	PageNumbers *HousePageNumbers     `json:"page_numbers"`
	Border      *ast.BorderConfig     `json:"border"`
}

// HousePageNumbers son los campos de ast.PageNumbersConfig que el PDF y el
// DOCX dibujan y que la opción acepta.
type HousePageNumbers struct {
	Enabled  bool   `json:"enabled"`
	Format   string `json:"format"`
	Position string `json:"position"`
}

// HouseCover es la portada de la organización. Sus textos llevan {{variables}}
// del documento y se escriben como texto plano, sin Markdown. Border es la
// línea bajo el título; su Position no aplica. Page dice si va en su propia
// hoja: own (también vacío) siempre, y auto solo si el índice está prendido;
// apagado, el contenido sigue debajo.
type HouseCover struct {
	Page     string            `json:"page"`
	Eyebrow  string            `json:"eyebrow"`
	Subtitle string            `json:"subtitle"`
	Fields   []HouseCoverField `json:"fields"`
	Summary  string            `json:"summary"`
	Border   *ast.BorderConfig `json:"border"`
}

// HouseCoverField es un renglón de la tabla de datos de la portada.
type HouseCoverField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// houseCoverMaxFields es el tope de renglones: más que eso no es una portada.
const houseCoverMaxFields = 20

// houseStyleMaxBytes es el tope del archivo: son una docena de textos cortos.
const houseStyleMaxBytes = 64 * 1024

// ReadHouseStyle lee y valida el archivo de --house-style.
func ReadHouseStyle(path string) (*HouseStyle, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the file: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, houseStyleMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read the file: %w", err)
	}
	if len(data) > houseStyleMaxBytes {
		return nil, fmt.Errorf("%s is too large: the limit is %d KB", path, houseStyleMaxBytes/1024)
	}
	style, err := ParseHouseStyle(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return style, nil
}

// ParseHouseStyle lee el JSON de --house-style. El contrato es cerrado: una
// clave que no existe, repetida o con otras mayúsculas, un tipo que no es el
// suyo o un valor que no se entiende son un error que nombra la clave.
func ParseHouseStyle(data []byte) (*HouseStyle, error) {
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if !utf8.Valid(data) {
		return nil, errors.New("invalid JSON: the file is not UTF-8")
	}
	var any interface{}
	if err := json.Unmarshal(data, &any); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			line := 1 + bytes.Count(data[:min(int(syntax.Offset), len(data))], []byte("\n"))
			return nil, fmt.Errorf("invalid JSON at line %d: %w", line, err)
		}
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	// encoding/json acepta claves repetidas y con otras mayúsculas, y toma
	// null por ausente: la forma se comprueba aparte.
	if err := checkHouseShape(json.NewDecoder(bytes.NewReader(data)), houseStyleShape, ""); err != nil {
		return nil, err
	}
	style := &HouseStyle{}
	if err := json.Unmarshal(data, style); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	style.clean()
	if err := style.validate(); err != nil {
		return nil, err
	}
	return style, nil
}

// houseShape es lo que se acepta en un lugar del JSON: un objeto con estos
// fields, un arreglo de items o, sin ninguno de los dos, un valor de tipo kind.
type houseShape struct {
	kind   string
	fields map[string]houseShape
	items  *houseShape
}

var houseStyleShape = func() houseShape {
	text, boolean := houseShape{kind: "a string"}, houseShape{kind: "true or false"}
	object := func(fields map[string]houseShape) houseShape {
		return houseShape{kind: "an object", fields: fields}
	}
	zones := object(map[string]houseShape{"left": text, "center": text, "right": text})
	border := object(map[string]houseShape{"enabled": boolean, "color": text, "width": text, "style": text, "position": text})
	field := object(map[string]houseShape{"label": text, "value": text})
	return object(map[string]houseShape{
		"header": object(map[string]houseShape{
			"logo":   object(map[string]houseShape{"source": text, "alt": text, "height": text, "position": text}),
			"text":   zones,
			"border": border,
		}),
		"footer": object(map[string]houseShape{
			"text":         zones,
			"notice":       text,
			"page_numbers": object(map[string]houseShape{"enabled": boolean, "format": text, "position": text}),
			"border":       border,
		}),
		"cover": object(map[string]houseShape{
			"page":     text,
			"eyebrow":  text,
			"subtitle": text,
			"fields":   {kind: "an array", items: &field},
			"summary":  text,
			"border":   object(map[string]houseShape{"enabled": boolean, "color": text, "width": text, "style": text}),
		}),
	})
}()

// checkHouseShape comprueba que lo que sigue en d tenga la forma shape. path
// es la clave donde está, para el error.
func checkHouseShape(d *json.Decoder, shape houseShape, path string) error {
	tok, err := d.Token()
	if err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	got := ""
	switch v := tok.(type) {
	case json.Delim:
		got = map[json.Delim]string{'{': "an object", '[': "an array"}[v]
	case string:
		got = "a string"
	case bool:
		got = "true or false"
	case float64:
		got = "a number"
	default:
		got = "null"
	}
	if got != shape.kind {
		if path == "" {
			path = "the file"
		}
		return fmt.Errorf("%s: expected %s, got %s", path, shape.kind, got)
	}
	if shape.items != nil {
		for i := 0; d.More(); i++ {
			if err := checkHouseShape(d, *shape.items, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if shape.fields == nil {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("invalid JSON: %w", err)
		}
		key, _ := tok.(string)
		at := strings.TrimPrefix(path+"."+key, ".")
		field, known := shape.fields[key]
		if !known {
			return fmt.Errorf("unknown key %q", at)
		}
		if seen[key] {
			return fmt.Errorf("key %q is repeated", at)
		}
		seen[key] = true
		if err := checkHouseShape(d, field, at); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

// oneLine deja s en una línea: un salto o un carácter de control se cambia por
// un espacio, como en --title (en un w:t sería XML inválido).
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s))
}

// clean deja cada texto en una línea (oneLine).
func (s *HouseStyle) clean() {
	line := func(p *string) { *p = oneLine(*p) }
	zones := func(t *ast.HeaderFooterText) {
		if t != nil {
			line(&t.Left)
			line(&t.Center)
			line(&t.Right)
		}
	}
	if h := s.Header; h != nil {
		zones(h.Text)
		if h.Logo != nil {
			line(&h.Logo.Alt)
		}
	}
	if f := s.Footer; f != nil {
		zones(f.Text)
		line(&f.Notice)
		if f.PageNumbers != nil {
			line(&f.PageNumbers.Format)
		}
	}
	if c := s.Cover; c != nil {
		line(&c.Eyebrow)
		line(&c.Subtitle)
		line(&c.Summary)
		for i := range c.Fields {
			line(&c.Fields[i].Label)
			line(&c.Fields[i].Value)
		}
	}
}

// validate revisa los valores. En un documento uno que no se entiende cae a
// su valor por defecto; aquí es un error, porque saldría mal en todos.
func (s *HouseStyle) validate() error {
	oneOf := func(key, v string, valid ...string) error {
		v = strings.ToLower(strings.TrimSpace(v))
		for _, w := range append(valid, "") {
			if v == w {
				return nil
			}
		}
		return fmt.Errorf("%s: %q is not valid (expected %s)", key, v, strings.Join(valid, ", "))
	}
	border := func(key string, b *ast.BorderConfig) error {
		if b == nil {
			return nil
		}
		if err := oneOf(key+".position", b.Position, "top", "bottom", "both"); err != nil {
			return err
		}
		checked := *b
		checked.Enabled = true // uno apagado también tiene que estar bien escrito
		if _, problems := readChromeRule(&checked, true, nil); len(problems) > 0 {
			return fmt.Errorf("%s.%s", key, problems[0])
		}
		return nil
	}
	if h := s.Header; h != nil {
		if l := h.Logo; l != nil {
			if strings.TrimSpace(l.Source) == "" {
				return errors.New("header.logo.source: a logo needs the path of its image")
			}
			if v := strings.TrimSpace(l.Height); v != "" {
				if _, ok := headerLogoHeightIn(v); !ok {
					return fmt.Errorf("header.logo.height: %q is not a length (cm, mm, in, pt, px, rem)", v)
				}
			}
			if err := oneOf("header.logo.position", l.Position, "left", "center", "right"); err != nil {
				return err
			}
		}
		if err := border("header.border", h.Border); err != nil {
			return err
		}
	}
	if f := s.Footer; f != nil {
		if n := f.PageNumbers; n != nil {
			if err := oneOf("footer.page_numbers.position", n.Position, "left", "center", "right"); err != nil {
				return err
			}
		}
		if err := border("footer.border", f.Border); err != nil {
			return err
		}
	}
	if c := s.Cover; c != nil {
		if err := oneOf("cover.page", c.Page, "own", "auto"); err != nil {
			return err
		}
		if err := c.validate(); err != nil {
			return err
		}
		return border("cover.border", c.Border)
	}
	return nil
}

// {{title}} en los textos de la organización es el título efectivo del
// documento (outputTitle), que puede salir del primer # o del nombre del
// archivo y entonces no está entre sus variables. Se cambia por una variable
// propia, así que los textos del documento se leen como siempre y todo se
// sustituye una sola vez: un título con {{...}} sale tal cual.
const (
	houseTitleVar       = "__doclang_house_title"
	houseNumberTitleVar = "__doclang_house_number_title"
)

func houseText(s, titleVar string) string {
	return strings.ReplaceAll(s, "{{title}}", "{{"+titleVar+"}}")
}

func houseZones(t *ast.HeaderFooterText) *ast.HeaderFooterText {
	if !hasZoneText(t) {
		return nil
	}
	return &ast.HeaderFooterText{Left: houseText(t.Left, houseTitleVar), Center: houseText(t.Center, houseTitleVar), Right: houseText(t.Right, houseTitleVar)}
}

// hasZoneText dice si t declara algún texto.
func hasZoneText(t *ast.HeaderFooterText) bool {
	return t != nil && strings.TrimSpace(t.Left+t.Center+t.Right) != ""
}

// houseChrome es un HouseStyle listo para combinarse con el encabezado y el
// pie de cada sección. nil es sin --house-style.
//
// Las reglas, con lo que la sección lleva ya resuelto (blockChromes):
//
//   - logo y notice salen siempre, también si la sección declara otro logo,
//     otro encabezado o enabled: false; el logo de la sección solo sale si el
//     de la organización no se puede usar (planChromes);
//   - text gana entero el de la sección si declara alguno de los tres;
//   - page_numbers gana el de la sección si declara la clave;
//   - border, lo mismo;
//   - con enabled: false no salen textos ni número, y el borde solo acompaña
//     al logo o al aviso.
type houseChrome struct {
	logo                       *ast.LogoConfig
	headerText, footerText     *ast.HeaderFooterText
	headerBorder, footerBorder *ast.BorderConfig
	pageNumbers                *ast.PageNumbersConfig
	notice                     string
	hasHeader, hasFooter       bool
}

func newHouseChrome(style *HouseStyle) *houseChrome {
	if style == nil || style.Header == nil && style.Footer == nil {
		return nil
	}
	out := &houseChrome{}
	if h := style.Header; h != nil {
		out.hasHeader, out.headerText, out.headerBorder = true, houseZones(h.Text), h.Border
		if h.Logo != nil {
			logo := *h.Logo
			logo.Alt = houseText(logo.Alt, houseTitleVar)
			out.logo = &logo
		}
	}
	if f := style.Footer; f != nil {
		out.hasFooter, out.footerText, out.footerBorder = true, houseZones(f.Text), f.Border
		out.notice = houseText(f.Notice, houseTitleVar)
		if n := f.PageNumbers; n != nil {
			out.pageNumbers = &ast.PageNumbersConfig{Enabled: n.Enabled, Format: houseText(n.Format, houseNumberTitleVar), Position: n.Position}
		}
	}
	return out
}

// houseLogoWarning es el aviso de un logo de --house-style que no se pudo
// usar, además del que dice por qué.
const houseLogoWarning = "--house-style: the header logo %q is not available and was left out"

// houseBodyGapPt es el aire mínimo, en puntos, entre el encabezado o el pie y
// el cuerpo con --house-style. Si el margen de la hoja ya deja más, queda ese.
const houseBodyGapPt = 13

// houseFit es la parte de un ancho que se da por buena al contar renglones en el
// PDF con --house-style. textEm cuenta 0.58 em por minúscula y una fuente de
// ancho fijo mide 0.60: sin esto, un texto al límite toma un renglón más que
// los contados y cae sobre la línea. Sin la opción la cuenta de renglones es la
// de siempre.
const houseFit = 0.95

// isLogo dice si logo es el de la organización.
func (h *houseChrome) isLogo(logo *ast.LogoConfig) bool {
	return h != nil && h.logo != nil && h.logo == logo
}

// withTitle es variables con el título del documento para los textos de la
// organización, sin sus marcas de Markdown. No modifica variables.
func (h *houseChrome) withTitle(variables map[string]interface{}, title string) map[string]interface{} {
	if h == nil {
		return variables
	}
	out := make(map[string]interface{}, len(variables)+2)
	for k, v := range variables {
		out[k] = v
	}
	title = titleText(title)
	out[houseTitleVar] = title
	// En el formato de la numeración, un {{current}} del título no es el
	// contador: se corta con un carácter de ancho cero.
	out[houseNumberTitleVar] = strings.NewReplacer("{{current}}", "{\u200C{current}}", "{{total}}", "{\u200C{total}}").Replace(title)
	return out
}

// over es el encabezado y el pie de una sección con los de la organización.
func (h *houseChrome) over(c blockChrome, s chromeSettings) blockChrome {
	if h == nil {
		return c
	}
	if h.hasHeader {
		if own := c.Header; own != nil && own.Enabled && h.logo != nil {
			c.ownLogo = own.Logo
		}
		c.Header = h.header(c.Header, s.legacyHeader)
		c.houseHeaderText = c.Header.Text != nil && c.Header.Text == h.headerText
	}
	if h.hasFooter {
		c.houseFooterText = c.Footer == nil || !hasZoneText(c.Footer.Text)
		c.Footer, c.notice, c.noticeAtLeft = h.footer(c.Footer, s)
	}
	return c
}

// header combina el encabezado de una sección, nil si no declara uno. legacy
// es que sin declararlo lleva el del tema page-view, el título al centro: se
// conserva si la organización no trae textos.
func (h *houseChrome) header(own *ast.HeaderConfig, legacy bool) *ast.HeaderConfig {
	out := &ast.HeaderConfig{Enabled: true, Logo: h.logo, Text: h.headerText, Border: h.headerBorder}
	if own == nil {
		if out.Text == nil && legacy {
			out.Text = &ast.HeaderFooterText{Center: "{{" + houseTitleVar + "}}"}
		}
		return out
	}
	if own.Border != nil {
		out.Border = own.Border
	}
	if !own.Enabled {
		out.Text = nil
		out.Enabled = h.logo != nil
		return out
	}
	if hasZoneText(own.Text) {
		out.Text = own.Text
	}
	if out.Logo == nil {
		out.Logo = own.Logo
	}
	return out
}

// footer combina el pie de una sección, como header. El aviso va a la
// izquierda si ahí no queda ni texto ni número (atLeft); si no, lo da aparte,
// para su propio renglón.
func (h *houseChrome) footer(own *ast.FooterConfig, s chromeSettings) (footer *ast.FooterConfig, notice string, atLeft bool) {
	hasNotice := !resolvesBlank(h.notice, s.variables)
	out := &ast.FooterConfig{Enabled: true, Text: h.footerText, PageNumbers: h.pageNumbers, Border: h.footerBorder}
	switch {
	case own == nil:
		if out.Text == nil && out.PageNumbers == nil && s.legacyFooter {
			out.PageNumbers = &ast.PageNumbersConfig{Enabled: true, Position: "center"}
		}
	case !own.Enabled:
		out.Text, out.PageNumbers = nil, nil
		out.Enabled = hasNotice
	default:
		if hasZoneText(own.Text) {
			out.Text = own.Text
		}
		if own.PageNumbers != nil {
			out.PageNumbers = own.PageNumbers
		}
	}
	if own != nil && own.Border != nil {
		out.Border = own.Border
	}
	if !hasNotice {
		return out, "", false
	}
	numberAtLeft := pageNumberFormat(out.PageNumbers, s.variables) != "" && zoneIndex(out.PageNumbers.Position, zoneRight) == zoneLeft
	if numberAtLeft || drawnTexts(out.Text, s.variables)[zoneLeft] != "" {
		return out, h.notice, false
	}
	text := ast.HeaderFooterText{}
	if out.Text != nil {
		text = *out.Text
	}
	text.Left = h.notice
	out.Text = &text
	return out, "", true
}

// numberFormatText es format con las {{variables}} del documento. En el formato
// de la numeración {{current}} y {{total}} son siempre los contadores, aunque el
// documento tenga variables con esos nombres. No modifica variables.
func numberFormatText(format string, variables map[string]interface{}) string {
	variables = maps.Clone(variables)
	delete(variables, "current")
	delete(variables, "total")
	return renderer.ProcessVariables(format, variables)
}

// pageNumberFormat es el formato de la numeración con sus {{variables}},
// salvo {{current}} y {{total}}; "" si no hay o queda en blanco.
func pageNumberFormat(n *ast.PageNumbersConfig, variables map[string]interface{}) string {
	if n == nil || !n.Enabled {
		return ""
	}
	format := numberFormatText(firstNonBlank(n.Format, pdfDefaultNumberFormat), variables)
	if strings.TrimSpace(format) == "" {
		return ""
	}
	return format
}
