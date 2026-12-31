// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"encoding/json"
	"reflect"
	"testing"

	"go.ziradocs.com/core/v2/diagnostics"
)

func hardBreakDoc(elements ...Element) *AST {
	pos := diagnostics.NewPosition(1, 1)
	doc := NewAST(pos)
	doc.ContentBlocks = []ContentBlock{*NewContentBlock(pos, "content")}
	doc.ContentBlocks[0].Elements = elements
	return doc
}

func TestHardBreaksContract(t *testing.T) {
	schema := compileASTSchema(t)
	pos := diagnostics.NewPosition(1, 1)
	declared := func(doc *AST) *AST {
		doc.FrontMatter = NewFrontMatterNode(pos)
		doc.FrontMatter.ASTCapabilities = []string{HardBreaksCapability}
		return doc
	}
	text := func(s string) Element { return NewTextElement(pos, s) }
	point := NewPointsElement(pos)
	point.ListType = "unordered"
	point.Items = []PointItem{{BaseNode: NewBaseNode(NodeTypePointItem, pos), Content: "a", SubPoints: []PointItem{{BaseNode: NewBaseNode(NodeTypePointItem, pos), Content: "b<br>c"}}}}
	quote := NewQuoteElement(pos, "a<br>b")
	callout := NewSpecialBlockElement(pos, "note", "a<br>b")
	callout.Elements = []Element{text("a<br>b")}
	column := NewColumnElement(pos, "")
	column.Elements = []Element{text("a<br>b")}
	grid := NewGridElement(pos)
	grid.Columns = []ColumnElement{*column}
	raw := NewTextElement(pos, "<h3>a<br>b</h3>")
	raw.IsRawHTML = true

	for _, tc := range []struct {
		name string
		doc  *AST
		used bool
	}{
		{"párrafo", declared(hardBreakDoc(text("a<br>b"))), true},
		{"escapado", declared(hardBreakDoc(text(`a\<br>b`))), true},
		{"punto anidado", declared(hardBreakDoc(point)), true},
		{"sin declarar", hardBreakDoc(text("a<br>b"), point), false},
		{"declarada sin usar", declared(hardBreakDoc(text("a b"))), false},
		{"solo en código", declared(hardBreakDoc(text("`a<br>b`"))), false},
		{"solo en un destino", declared(hardBreakDoc(text("[a](b<br>c)"))), false},
		{"solo en una cita", declared(hardBreakDoc(quote)), false},
		{"solo en un bloque :::", declared(hardBreakDoc(callout)), false},
		{"columna tipada", declared(hardBreakDoc(grid)), true},
		{"solo en HTML crudo", declared(hardBreakDoc(raw)), false},
	} {
		SetTableContract(tc.doc)
		version, caps := LegacySchemaVersion, []string(nil)
		if tc.used {
			version, caps = HardBreaksSchemaVersion, []string{HardBreaksCapability}
		}
		if UsesHardBreaks(tc.doc) != tc.used || tc.doc.SchemaVersion != version || !reflect.DeepEqual([]string(tc.doc.Capabilities), caps) {
			t.Errorf("%s: uses=%v contract=%s %v", tc.name, UsesHardBreaks(tc.doc), tc.doc.SchemaVersion, tc.doc.Capabilities)
		}
		data, _ := json.Marshal(tc.doc)
		var root map[string]any
		_ = json.Unmarshal(data, &root)
		if err := schema.Validate(root); err != nil {
			t.Errorf("%s: el schema lo rechaza: %v", tc.name, err)
		}
		decoded, err := DecodeAST(data)
		if err != nil {
			t.Errorf("%s: DecodeAST: %v", tc.name, err)
			continue
		}
		// La política declarada sobrevive al JSON, que no lleva el frontmatter
		// fuente.
		if UsesHardBreaks(decoded) != tc.used {
			t.Errorf("%s: tras el JSON uses=%v", tc.name, UsesHardBreaks(decoded))
		}
	}

	// Declararla sin ningún <br> la rechazan los dos.
	doc := declared(hardBreakDoc(text("a<br>b")))
	SetTableContract(doc)
	data, _ := json.Marshal(doc)
	for name, mutate := range map[string]func(map[string]any){
		"capability sin <br>": func(root map[string]any) {
			root["contentBlocks"].([]any)[0].(map[string]any)["elements"].([]any)[0].(map[string]any)["content"] = "a b"
		},
		"versión anterior":     func(root map[string]any) { root["schemaVersion"] = MathImageSchemaVersion },
		"versión legada":       func(root map[string]any) { root["schemaVersion"] = LegacySchemaVersion },
		"versión sin declarar": func(root map[string]any) { delete(root, "capabilities") },
	} {
		var root map[string]any
		_ = json.Unmarshal(data, &root)
		mutate(root)
		candidate, _ := json.Marshal(root)
		if _, err := DecodeAST(candidate); err == nil {
			t.Errorf("el decodificador aceptó %s", name)
		}
		if err := schema.Validate(root); err == nil {
			t.Errorf("el schema aceptó %s", name)
		}
	}
}

// Un <br> que solo está dentro de un bloque ::: no usa la capability: el
// decodificador rechaza la declaración aunque la expresión del schema, que no
// mira dónde está, la acepte, y a un filtro que la deja así se le quita.
func TestHardBreaksOnlyInsideCallout(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	callout := NewSpecialBlockElement(pos, "note", "a<br>b")
	callout.Elements = []Element{NewTextElement(pos, "a<br>b")}
	doc := hardBreakDoc(callout)
	doc.SchemaVersion, doc.Capabilities = HardBreaksSchemaVersion, []string{HardBreaksCapability}
	data, _ := json.Marshal(doc)
	if _, err := DecodeAST(data); err == nil {
		t.Error("el decodificador aceptó la capability sin ningún párrafo que la use")
	}
	out, _ := PruneUnusedCapabilities(data)
	if decoded, err := DecodeAST(out); err != nil || decoded.SchemaVersion != LegacySchemaVersion {
		t.Errorf("tras quitarla: %v", err)
	}
}

// Un filtro que quita el último <br> deja la capability declarada sin
// contenido: se quita y la versión baja.
func TestPruneUnusedHardBreaks(t *testing.T) {
	doc := hardBreakDoc(NewTextElement(diagnostics.NewPosition(1, 1), "a b"))
	doc.SchemaVersion, doc.Capabilities = HardBreaksSchemaVersion, []string{HardBreaksCapability}
	data, _ := json.Marshal(doc)
	out, dropped := PruneUnusedCapabilities(data)
	decoded, err := DecodeAST(out)
	if err != nil || len(dropped) != 1 || decoded.SchemaVersion != LegacySchemaVersion {
		t.Fatalf("dropped=%v err=%v", dropped, err)
	}
}
