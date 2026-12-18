// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

func TestFormatSlideTextPropertiesConvertFlexWithoutChangingTitles(t *testing.T) {
	flex := `---
mode: flex
title: Prueba
---

## Una "cita" breve

Uno.

---

## "Una cita" y **énfasis**

Dos.

---

## Una cita "breve"

Tres.
`
	original := parseSlides(t, flex)
	want := slideTitleFields(original)
	formatted, err := FormatStrict(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`  title_json: "Una \"cita\" breve"`,
		`  title_json: "\"Una cita\" y **énfasis**"`,
		`  title_json: "Una cita \"breve\""`,
	} {
		if !strings.Contains(formatted, line+"\n") {
			t.Errorf("falta %q en formato strict", line)
		}
	}
	if got := slideTitleFields(parseSlides(t, formatted)); !reflect.DeepEqual(got, want) {
		t.Fatalf("el formato cambió title o titleHTML: %q, se esperaba %q", got, want)
	}
	if got := slideTitleFields(parseSlides(t, flex)); !reflect.DeepEqual(got, want) {
		t.Fatalf("el formato cambió el documento flex original: %q, se esperaba %q", got, want)
	}
	if again, err := FormatStrict(parseSlides(t, formatted)); err != nil || again != formatted {
		t.Fatalf("format strict no es idempotente: %v\n%s", err, again)
	}
}

func slideTitleFields(doc *ast.AST) [][2]string {
	renderer.PopulateInlineHTML(doc, doc.FrontMatter.BuildVariables())
	fields := make([][2]string, 0, len(doc.ContentBlocks))
	for _, b := range doc.ContentBlocks {
		fields = append(fields, [2]string{b.Title, b.TitleHTML})
	}
	return fields
}

func TestFormatSlideTextPropertiesReadExactValues(t *testing.T) {
	source := `---
mode: strict
title: Prueba
---

SLIDE content
  heading_json: "\"Texto inicial"
  title_json: "Ruta C:\\nuevo, *comillas* \"internas\" y final \""
  subtitle_json: "ñ \uD83D\uDE00\t\u2028\uFFFD"
  kicker_json: "Lista <a> & \""
  logo_json: "assets/mi\u0020logo.png"
  TEXT
    Texto.

SLIDE closing
  title: "Ruta C:\nuevo y \u0022"
  heading: "Una "cita" interna"
  TEXT
    Texto.
`
	doc := parseSlides(t, source)
	b := doc.ContentBlocks[0]
	if b.Heading != `"Texto inicial` || b.Title != `Ruta C:\nuevo, *comillas* "internas" y final "` ||
		b.Subtitle != "ñ 😀\t\u2028\ufffd" || b.Kicker != `Lista <a> & "` || b.Logo != "assets/mi logo.png" {
		t.Fatalf("propiedades inesperadas: %q %q %q %q %q", b.Heading, b.Title, b.Subtitle, b.Kicker, b.Logo)
	}
	legacy := doc.ContentBlocks[1]
	if legacy.Title != `Ruta C:\nuevo y \u0022` || legacy.Heading != `Una "cita" interna` {
		t.Fatalf("cambió la lectura de las propiedades anteriores: %q / %q", legacy.Title, legacy.Heading)
	}
	formatted, err := FormatStrict(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`  title: "Ruta C:\nuevo y \u0022"`,
		`  heading_json: "Una \"cita\" interna"`,
		`  kicker_json: "Lista <a> & \""`,
		`  logo: "assets/mi logo.png"`,
	} {
		if !strings.Contains(formatted, line+"\n") {
			t.Errorf("se esperaba la forma canónica %q", line)
		}
	}
	formattedDoc := parseSlides(t, formatted)
	if got := formattedDoc.ContentBlocks[0]; got.Heading != b.Heading || got.Title != b.Title ||
		got.Subtitle != b.Subtitle || got.Kicker != b.Kicker || got.Logo != b.Logo {
		t.Fatalf("el formato cambió los valores de la primera lámina")
	}
	if got, want := slideTitleFields(formattedDoc), slideTitleFields(doc); !reflect.DeepEqual(got, want) {
		t.Fatalf("el formato cambió title o titleHTML: %q, se esperaba %q", got, want)
	}
}

func TestSlideTextJSONRejectsMalformedAndDuplicateProperties(t *testing.T) {
	tests := []struct{ name, properties, diagnostic string }{
		{"null", `title_json: null`, "expects a JSON string"},
		{"array", `title_json: ["A"]`, "expects a JSON string"},
		{"trailing", `title_json: "A" "B"`, "expects a JSON string"},
		{"bad escape", `title_json: "a\q"`, "expects a JSON string"},
		{"lone surrogate", `title_json: "\uD83D"`, "expects a JSON string"},
		{"lone low surrogate", `title_json: "\uDE00"`, "expects a JSON string"},
		{"surrogate then letter", `title_json: "\uD83D\u0061"`, "expects a JSON string"},
		{"decoded line break", `title_json: "a\n  TEXT"`, "expects a JSON string"},
		{"decoded CR", `title_json: "a\u000d"`, "expects a JSON string"},
		{"repeat alias", "title_json: \"A\"\n  title_json: \"B\"", "title must appear only once"},
		{"legacy then JSON", "title: \"A\"\n  title_json: \"B\"", "title must appear only once"},
		{"JSON then legacy", "title_json: \"A\"\n  title: \"B\"", "title must appear only once"},
		{"layout aliases", `columns_json: "2"`, "Unknown content block property"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := "---\nmode: strict\n---\n\nSLIDE content\n  " + tt.properties + "\n  TEXT\n    Texto.\n"
			_, diags := parser.New(util.NewNoop()).Parse(source, "synthetic.slidelang")
			for _, d := range diags {
				if d.IsError() && strings.Contains(d.Message, tt.diagnostic) {
					return
				}
			}
			t.Fatalf("falta el error %q: %v", tt.diagnostic, diags)
		})
	}
	const document = "---\nmode: strict\n---\n\nSECTION \"Uno\"\n  title_json: \"Texto\"\n"
	_, diags := parser.New(util.NewNoop()).ParseDocument(document, "synthetic.doclang")
	for _, d := range diags {
		if d.IsError() && strings.Contains(d.Message, "Unknown SECTION property") {
			return
		}
	}
	t.Fatalf("DocLang no debe leer propiedades JSON de SLIDE: %v", diags)
}
