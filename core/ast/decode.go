// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// discriminator es la forma mínima para leer el campo "type" (BaseNode.Type)
// de un fragmento JSON de Element sin comprometerse a decodificarlo entero.
type discriminator struct {
	Type NodeType `json:"type"`
}

// DecodeElement decodifica un único fragmento JSON de ast.Element,
// despachando por su discriminador ("type", BaseNode.Type) al struct
// concreto correspondiente. Es la contraparte de decodificación del
// contrato JSON —hoy solo hay encoder (json.Marshal vía la interfaz
// Element/Node)— necesaria porque encoding/json no puede deserializar una
// interfaz sellada (Element.element() no exportado) sin ayuda: no hay forma
// de que encoding/json sepa a qué struct concreto instanciar un
// []Element sin este paso explícito.
//
// Usado por ContentBlock.UnmarshalJSON y ColumnElement.UnmarshalJSON —los
// dos únicos sitios con un campo []Element (nodes.go: ContentBlock.Elements,
// ColumnElement.Elements)— y por DecodeAST para reconstruir un *AST completo
// desde JSON (p. ej. la salida de un filtro externo del --filter de #240;
// ver ast/filter.go para las garantías de seguridad de ESE caller
// específico — este decoder es de propósito general y no las impone).
func DecodeElement(raw json.RawMessage) (Element, error) {
	var d discriminator
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("decoding element discriminator: %w", err)
	}

	var target Element
	switch d.Type {
	case NodeTypeText:
		target = &TextElement{}
	case NodeTypePoints:
		target = &PointsElement{}
	case NodeTypeCode:
		target = &CodeElement{}
	case NodeTypeImage:
		target = &ImageElement{}
	case NodeTypeDirective:
		target = &DirectiveNode{}
	case NodeTypeTable:
		target = &TableElement{}
	case NodeTypeSpecialBlock:
		target = &SpecialBlockElement{}
	case NodeTypeCodeGroup:
		target = &CodeGroupElement{}
	case NodeTypeMermaid:
		target = &MermaidElement{}
	case NodeTypePlantUML:
		target = &PlantUMLElement{}
	case NodeTypeChart:
		target = &ChartElement{}
	case NodeTypeMap:
		target = &MapElement{}
	case NodeTypeQuote:
		target = &QuoteElement{}
	case NodeTypeChecklist:
		target = &ChecklistElement{}
	case NodeTypeQuiz:
		target = &QuizElement{}
	case NodeTypePoll:
		target = &PollElement{}
	case NodeTypeMetric:
		target = &MetricElement{}
	case NodeTypeHeading:
		target = &HeadingElement{}
	case NodeTypeGrid:
		target = &GridElement{}
	case NodeTypeColumn:
		target = &ColumnElement{}
	case NodeTypeMath:
		target = &MathElement{}
	case NodeTypeMedia:
		target = &MediaElement{}
	default:
		return nil, fmt.Errorf("unknown element discriminator %q", d.Type)
	}

	// target ya es un puntero (p. ej. *TextElement); json.Unmarshal necesita
	// el puntero al puntero solo si target fuera una interfaz vacía — acá
	// target es concreto, así que se decodifica directo sobre él.
	if err := json.Unmarshal(raw, target); err != nil {
		return nil, fmt.Errorf("decoding %s element: %w", d.Type, err)
	}
	return target, nil
}

// contentBlockAlias evita la recursión infinita de UnmarshalJSON: mismo
// layout que ContentBlock pero con Elements como []json.RawMessage — un
// alias de tipo (`type X ContentBlock`) NO hereda los métodos de ContentBlock
// (UnmarshalJSON), así que json.Unmarshal usa la reflexión por defecto sobre
// él en vez de volver a llamarse a sí mismo.
type contentBlockAlias struct {
	BaseNode
	BlockType            string                            `json:"blockType,omitempty"`
	Title                string                            `json:"title,omitempty"`
	TitleHTML            string                            `json:"titleHTML,omitempty"`
	Heading              string                            `json:"heading,omitempty"`
	HeadingHTML          string                            `json:"headingHTML,omitempty"`
	Subtitle             string                            `json:"subtitle,omitempty"`
	SubtitleHTML         string                            `json:"subtitleHTML,omitempty"`
	Kicker               string                            `json:"kicker,omitempty"`
	KickerHTML           string                            `json:"kickerHTML,omitempty"`
	Logo                 string                            `json:"logo,omitempty"`
	Elements             []json.RawMessage                 `json:"elements"`
	HeaderFooterOverride *ContentBlockHeaderFooterOverride `json:"header_footer_override,omitempty"`
	LayoutConfig         *LayoutConfig                     `json:"layout_config,omitempty"`
}

// UnmarshalJSON decodifica un ContentBlock, despachando polimórficamente su
// campo Elements vía DecodeElement (nodes.go:150 es uno de los 2 únicos
// sitios []Element del AST).
func (c *ContentBlock) UnmarshalJSON(data []byte) error {
	var alias contentBlockAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return fmt.Errorf("decoding content block: %w", err)
	}

	c.BaseNode = alias.BaseNode
	c.BlockType = alias.BlockType
	c.Title = alias.Title
	c.TitleHTML = alias.TitleHTML
	c.Heading = alias.Heading
	c.HeadingHTML = alias.HeadingHTML
	c.Subtitle = alias.Subtitle
	c.SubtitleHTML = alias.SubtitleHTML
	c.Kicker = alias.Kicker
	c.KickerHTML = alias.KickerHTML
	c.Logo = alias.Logo
	c.HeaderFooterOverride = alias.HeaderFooterOverride
	c.LayoutConfig = alias.LayoutConfig

	c.Elements = make([]Element, 0, len(alias.Elements))
	for _, raw := range alias.Elements {
		elem, err := DecodeElement(raw)
		if err != nil {
			return fmt.Errorf("decoding content block elements: %w", err)
		}
		c.Elements = append(c.Elements, elem)
	}
	return nil
}

// columnElementAlias — mismo patrón que contentBlockAlias, para el segundo
// (y único otro) sitio []Element: ColumnElement.Elements (nodes.go:564).
type columnElementAlias struct {
	BaseNode
	Content     string            `json:"content"`
	ContentHTML string            `json:"contentHTML,omitempty"`
	Elements    []json.RawMessage `json:"elements,omitempty"`
}

func (c *ColumnElement) UnmarshalJSON(data []byte) error {
	var alias columnElementAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return fmt.Errorf("decoding column element: %w", err)
	}

	c.BaseNode = alias.BaseNode
	c.Content = alias.Content
	c.ContentHTML = alias.ContentHTML

	c.Elements = make([]Element, 0, len(alias.Elements))
	for _, raw := range alias.Elements {
		elem, err := DecodeElement(raw)
		if err != nil {
			return fmt.Errorf("decoding column elements: %w", err)
		}
		c.Elements = append(c.Elements, elem)
	}
	return nil
}

// frontMatterAlias es FrontMatterNode sin UnmarshalJSON, para decodificarlo
// con la reflexión estándar desde FrontMatterNode.UnmarshalJSON (los números
// de variables: ver variable_text.go).
type frontMatterAlias FrontMatterNode

// UnmarshalJSON decodifica el front matter y vuelve a leer los números de
// variables sin pasar por float64 (issue #560): un entero sale int64 (o
// uint64) con todos sus dígitos y un decimal float64, y -0 sale 0. Con la
// reflexión estándar todos quedaban en float64, y un entero de más de 2^53
// perdía dígitos: el mismo documento escribía otro número después de un
// --filter, también en un filtro Go que lee el AST con json.Unmarshal. Solo
// vuelve a leer cuando hay un float64 entre las variables.
func (fm *FrontMatterNode) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*frontMatterAlias)(fm)); err != nil {
		return err
	}
	if !hasFloat(fm.Variables) {
		return nil
	}
	var probe struct {
		Variables map[string]interface{} `json:"variables"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&probe); err != nil {
		return err
	}
	for k, v := range probe.Variables {
		fm.Variables[k] = jsonNumbers(v)
	}
	return nil
}

// DecodeAST decodifica un *AST completo desde JSON. encoding/json invoca
// automáticamente ContentBlock.UnmarshalJSON para cada elemento de
// AST.ContentBlocks (es un []ContentBlock, no []Element, así que el propio
// AST no necesita su propio UnmarshalJSON custom); FrontMatterNode no es
// polimórfico (Variables es un map plano): su UnmarshalJSON solo vuelve a
// leer los números de Variables sin pasar por float64 (issue #560).
func DecodeAST(data []byte) (*AST, error) {
	if err := ValidateRawTableContract(data); err != nil {
		return nil, fmt.Errorf("decoding AST contract: %w", err)
	}
	var doc AST
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decoding AST: %w", err)
	}
	if issues := ValidateNodeIDs(&doc); len(issues) != 0 {
		return nil, fmt.Errorf("decoding AST: %s", issues[0].String())
	}
	if err := ValidateTableContract(&doc); err != nil {
		return nil, fmt.Errorf("decoding AST: %w", err)
	}
	// Una fila con menos celdas que el encabezado (un filtro que recortó una,
	// un AST escrito a mano) llega completa a los generadores, como la que
	// lee el parser; el linter la avisa con TABLE010.
	PadShortTableRows(&doc, func(table *TableElement, row, have, want int) {
		table.markDecodePadded(row, have, want)
	})
	return &doc, nil
}

// specialBlockElementAlias — mismo patrón que columnElementAlias, para el
// tercer sitio []Element: SpecialBlockElement.Elements (nodes.go). A
// diferencia de columnElementAlias (que no declara LangRuns/DiscardedLangRuns
// y por lo tanto los pierde al decodificar — un gap preexistente, fuera de
// alcance acá), este alias lista TODOS los campos de SpecialBlockElement para
// no repetir esa omisión.
type specialBlockElementAlias struct {
	BaseNode
	BlockType         string            `json:"blockType"`
	Title             string            `json:"title,omitempty"`
	TitleHTML         string            `json:"titleHTML,omitempty"`
	Content           string            `json:"content"`
	ContentHTML       string            `json:"contentHTML,omitempty"`
	LangRuns          []LangRun         `json:"langRuns,omitempty"`
	DiscardedLangRuns []LangRun         `json:"discardedLangRuns,omitempty"`
	Icon              string            `json:"icon,omitempty"`
	Elements          []json.RawMessage `json:"elements,omitempty"`
}

func (s *SpecialBlockElement) UnmarshalJSON(data []byte) error {
	var alias specialBlockElementAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return fmt.Errorf("decoding special block element: %w", err)
	}

	s.BaseNode = alias.BaseNode
	s.BlockType = alias.BlockType
	s.Title = alias.Title
	s.TitleHTML = alias.TitleHTML
	s.Content = alias.Content
	s.ContentHTML = alias.ContentHTML
	s.LangRuns = alias.LangRuns
	s.DiscardedLangRuns = alias.DiscardedLangRuns
	s.Icon = alias.Icon

	s.Elements = make([]Element, 0, len(alias.Elements))
	for _, raw := range alias.Elements {
		elem, err := DecodeElement(raw)
		if err != nil {
			return fmt.Errorf("decoding special block elements: %w", err)
		}
		s.Elements = append(s.Elements, elem)
	}
	return nil
}

// element() no aplica acá — element() es el marcador de Element, y ColumnElement
// ya lo implementa en nodes.go; este archivo solo agrega (de)serialización.
var _ Element = (*ColumnElement)(nil)
var _ Element = (*SpecialBlockElement)(nil)
