// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package xref

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

func pos() diagnostics.Position { return diagnostics.Position{Line: 1, Column: 1} }

func TestAssignNumbers_SeparateCountersPerKind(t *testing.T) {
	img1 := ast.NewImageElement(pos(), "a.png", "a")
	img1.Label = "fig:uno"
	img2 := ast.NewImageElement(pos(), "b.png", "b")
	img2.Label = "fig:dos"
	tbl1 := ast.NewTableElement(pos())
	tbl1.Label = "tbl:uno"
	unlabeled := ast.NewImageElement(pos(), "c.png", "c") // sin label: no se numera

	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, img1, tbl1, img2, unlabeled)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	table, err := AssignNumbers(doc)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if img1.Number != 1 {
		t.Errorf("img1.Number = %d, want 1", img1.Number)
	}
	if img2.Number != 2 {
		t.Errorf("img2.Number = %d, want 2 (figuras cuentan independiente de tablas)", img2.Number)
	}
	if tbl1.Number != 1 {
		t.Errorf("tbl1.Number = %d, want 1 (tablas tienen su propio contador)", tbl1.Number)
	}
	if unlabeled.Number != 0 {
		t.Errorf("unlabeled.Number = %d, want 0 (sin label no se numera)", unlabeled.Number)
	}

	if table["fig:uno"].Kind != KindFigure || table["fig:uno"].Number != 1 {
		t.Errorf("table[fig:uno] = %+v, want {Figura 1 ...}", table["fig:uno"])
	}
	if table["tbl:uno"].Kind != KindTable || table["tbl:uno"].Number != 1 {
		t.Errorf("table[tbl:uno] = %+v, want {Tabla 1 ...}", table["tbl:uno"])
	}
}

func TestAssignNumbers_DuplicateLabelErrors(t *testing.T) {
	img1 := ast.NewImageElement(pos(), "a.png", "a")
	img1.Label = "fig:x"
	img2 := ast.NewImageElement(pos(), "b.png", "b")
	img2.Label = "fig:x" // duplicado

	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, img1, img2)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	_, err := AssignNumbers(doc)
	if err == nil {
		t.Fatal("esperaba error por label duplicado")
	}
}

func TestResolveRefs_InTextElement(t *testing.T) {
	table := Table{"fig:x": {Kind: KindFigure, Number: 3, AnchorID: "fig-x"}}
	text := ast.NewTextElement(pos(), `ver \ref{fig:x} para más detalle`)
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, text)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	if err := ResolveRefs(doc, table); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := "ver [Figura 3](#fig-x) para más detalle"
	if text.Content != want {
		t.Errorf("Content = %q, want %q", text.Content, want)
	}
}

func TestResolveRefs_InsideBulletPoint(t *testing.T) {
	// Caso señalado explícitamente: un \ref dentro de un item de lista debe
	// resolverse igual que en TextElement — NO solo en TextElement.Content.
	table := Table{"tbl:datos": {Kind: KindTable, Number: 2, AnchorID: "tbl-datos"}}
	points := ast.NewPointsElement(pos())
	item := ast.NewPointItem(pos(), `resumen en \ref{tbl:datos}`)
	points.Items = append(points.Items, *item)
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, points)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	if err := ResolveRefs(doc, table); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := "resumen en [Tabla 2](#tbl-datos)"
	if got := doc.ContentBlocks[0].Elements[0].(*ast.PointsElement).Items[0].Content; got != want {
		t.Errorf("PointItem.Content = %q, want %q", got, want)
	}
}

func TestResolveRefs_InsideCaption(t *testing.T) {
	// Caso señalado explícitamente: un \ref dentro de un caption (no solo
	// TextElement).
	table := Table{"fig:otra": {Kind: KindFigure, Number: 5, AnchorID: "fig-otra"}}
	img := ast.NewImageElement(pos(), "x.png", "alt")
	img.Caption = `comparar con \ref{fig:otra}`
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, img)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	if err := ResolveRefs(doc, table); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := "comparar con [Figura 5](#fig-otra)"
	if img.Caption != want {
		t.Errorf("Caption = %q, want %q", img.Caption, want)
	}
}

func TestResolveRefs_UnresolvedLabelErrors(t *testing.T) {
	text := ast.NewTextElement(pos(), `ver \ref{no-existe}`)
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, text)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	err := ResolveRefs(doc, Table{})
	if err == nil {
		t.Fatal("esperaba error por \\ref sin resolver")
	}
	if !strings.Contains(err.Error(), "no-existe") {
		t.Errorf("el error debe nombrar el label sin resolver: %v", err)
	}
}

func TestTransform_ForwardReference(t *testing.T) {
	// \ref{fig:despues} PRECEDE a la definición de "fig:despues" en el
	// documento — solo funciona porque AssignNumbers completa TODO el
	// documento antes de que ResolveRefs corra (dos fases, no interleaved).
	textBefore := ast.NewTextElement(pos(), `como se ve en \ref{fig:despues}`)
	img := ast.NewImageElement(pos(), "x.png", "alt")
	img.Label = "fig:despues"

	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, textBefore, img)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	out, err := Transform(doc)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	got := out.ContentBlocks[0].Elements[0].(*ast.TextElement).Content
	want := "como se ve en [Figura 1](#fig-despues)"
	if got != want {
		t.Errorf("Content = %q, want %q (forward reference no resuelto)", got, want)
	}
}

func TestTransform_NoLabelsIsNoOp(t *testing.T) {
	text := ast.NewTextElement(pos(), "texto normal sin refs")
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, text)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	out, err := Transform(doc)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if out.ContentBlocks[0].Elements[0].(*ast.TextElement).Content != "texto normal sin refs" {
		t.Error("documento sin labels/refs no debería modificarse")
	}
}

func TestAnchorID_Slugifies(t *testing.T) {
	cases := map[string]string{
		"fig:arquitectura":  "fig-arquitectura",
		"Fig: Arquitectura": "fig-arquitectura",
		"  espacios  ":      "espacios",
		"a---b":             "a-b",
	}
	for in, want := range cases {
		if got := AnchorID(in); got != want {
			t.Errorf("AnchorID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLabels_DefaultsToSpanish(t *testing.T) {
	for _, lang := range []string{"", "es-MX", "ja-JP"} {
		got := Labels(lang)
		if got[KindFigure] != "Figura" || got[KindTable] != "Tabla" || got[KindEquation] != "Ecuación" {
			t.Errorf("Labels(%q) = %+v, want los labels en español (fallback)", lang, got)
		}
	}
}

func TestLabels_UsesOtherSupportedLanguages(t *testing.T) {
	for lang, want := range map[string][3]string{
		"fr-CA": {"Figure", "Tableau", "Équation"},
		"pt-BR": {"Figura", "Tabela", "Equação"},
	} {
		got := Labels(lang)
		if got[KindFigure] != want[0] || got[KindTable] != want[1] || got[KindEquation] != want[2] {
			t.Errorf("Labels(%q) = %+v, want %v", lang, got, want)
		}
	}
}

func TestLabels_English(t *testing.T) {
	got := Labels("en")
	if got[KindFigure] != "Figure" || got[KindTable] != "Table" || got[KindEquation] != "Equation" {
		t.Errorf("Labels(\"en\") = %+v, want Figure/Table/Equation", got)
	}
}

// TestLabels_EnglishBCP47Variants cubre un hallazgo de revisión: el doc
// comment de Labels (y el de FrontMatter.Lang) prometen "tag BCP 47 tal como
// llega" con "en-US" como ejemplo explícito, pero antes de este fix el
// switch comparaba lang ENTERO contra el literal "en" — así que "en-US",
// "en-GB" y "EN" (mayúsculas) caían al default en español, contradiciendo
// esa misma documentación.
func TestLabels_EnglishBCP47Variants(t *testing.T) {
	for _, lang := range []string{"en-US", "en-GB", "EN", "en-US-x-test"} {
		got := Labels(lang)
		if got[KindFigure] != "Figure" || got[KindTable] != "Table" || got[KindEquation] != "Equation" {
			t.Errorf("Labels(%q) = %+v, want Figure/Table/Equation (mismo idioma primario que \"en\")", lang, got)
		}
	}
}

// TestResolveRefs_RespectsLang es el repro del audit 2026-09-11 (F7): un
// documento con `lang: en` seguía mostrando "Tabla 1" en el texto resuelto
// de un \ref, porque ResolveRefs no tenía forma de saber el idioma
// declarado — entry.Kind (el string "Tabla") se usaba directo como texto.
func TestResolveRefs_RespectsLang(t *testing.T) {
	table := Table{"tbl:datos": {Kind: KindTable, Number: 1, AnchorID: "tbl-datos"}}
	text := ast.NewTextElement(pos(), `see \ref{tbl:datos}`)
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, text)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)
	doc.FrontMatter = &ast.FrontMatterNode{Lang: "en"}

	if err := ResolveRefs(doc, table); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := "see [Table 1](#tbl-datos)"
	if text.Content != want {
		t.Errorf("Content = %q, want %q (lang=en debe producir \"Table\", no \"Tabla\")", text.Content, want)
	}
}

// TestTransform_ReadsFrontMatterLang confirma que el built-in de #239
// (Transform, lo que corre en el pipeline real) deriva lang de
// doc.FrontMatter.Lang sin que el caller tenga que pasarlo aparte.
func TestTransform_ReadsFrontMatterLang(t *testing.T) {
	tbl := ast.NewTableElement(pos())
	tbl.Label = "tbl:x"
	text := ast.NewTextElement(pos(), `see \ref{tbl:x}`)
	block := ast.NewContentBlock(pos(), "content")
	block.Elements = append(block.Elements, tbl, text)
	doc := ast.NewAST(pos())
	doc.ContentBlocks = append(doc.ContentBlocks, *block)
	doc.FrontMatter = &ast.FrontMatterNode{Lang: "en"}

	if _, err := Transform(doc); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := "see [Table 1](#tbl-x)"
	if got := doc.ContentBlocks[0].Elements[1].(*ast.TextElement).Content; got != want {
		t.Errorf("Content = %q, want %q", got, want)
	}
}
