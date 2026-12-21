// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

const docxReproducibleSource = `---
title: Informe reproducible
author: Ana
date: 2026-12-21
---

# Informe reproducible

Texto con **negrita**, ` + "`código`" + ` y un [enlace](https://example.com/uno).

| Control | Resultado |
| --- | --- |
| Carga | 2 duplicados |
| Pruebas | 6 de 6 |

1. Primero
2. Segundo

- Viñeta A
- Viñeta B

` + "```bash\nnpm run test:smoke\nnpm run build\necho listo\n```" + `

![Logo](logo.png)

## Segunda parte

Otro [enlace](https://example.com/dos) y otra imagen:

![Sello](sello.png)

:::info
Un aviso.
:::
`

// docxReproducibleBuild genera el DOCX de docxReproducibleSource (con
// índice, numeración, encabezado y pie, dos imágenes y dos vínculos
// externos) y devuelve sus bytes.
func docxReproducibleBuild(t *testing.T, dir string) []byte {
	t.Helper()
	opts := GeneratorOptions{
		Format:       "docx",
		Theme:        "professional",
		TOC:          true,
		Numbering:    true,
		TitleBlock:   true,
		AssetRoot:    dir,
		ChromiumPath: filepath.Join(dir, "no-chromium"),
		HeaderFooter: tipografiaHeaderFooter(),
	}
	output := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(parseTipografia(t, docxReproducibleSource), output, opts); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	b, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeReproduciblePNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for x := 0; x < 64; x++ {
		for y := 0; y < 32; y++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestDOCXReproducible_SameInputSameBytes: la misma entrada da el mismo
// DOCX, byte por byte. Antes styles.xml, los .rels y [Content_Types].xml
// salían en el orden en que docxgo recorre sus mapas, distinto en cada
// corrida. Con dos elementos en un mapa, tres corridas coinciden por azar
// una de cada cuatro veces; veinte ya no.
func TestDOCXReproducible_SameInputSameBytes(t *testing.T) {
	dir := t.TempDir()
	writeReproduciblePNG(t, filepath.Join(dir, "logo.png"), color.RGBA{0x20, 0x40, 0x80, 0xff})
	writeReproduciblePNG(t, filepath.Join(dir, "sello.png"), color.RGBA{0x80, 0x20, 0x20, 0xff})

	first := docxReproducibleBuild(t, dir)
	parts := docxZipParts(t, first)
	for _, want := range []string{"word/header1.xml", "word/footer1.xml", "word/media/image1.png", "word/media/image2.png", "word/numbering.xml"} {
		if _, ok := parts[want]; !ok {
			t.Fatalf("the sample should exercise %s; parts: %v", want, slices.Sorted(mapKeys(parts)))
		}
	}
	if !strings.Contains(string(parts["word/document.xml"]), "TOC ") {
		t.Fatal("the sample should carry a table of contents field")
	}
	for i := 1; i < 20; i++ {
		if got := docxReproducibleBuild(t, dir); !bytes.Equal(got, first) {
			for name, b := range docxZipParts(t, got) {
				if !bytes.Equal(b, parts[name]) {
					t.Errorf("build %d: %s differs from the first build", i+1, name)
				}
			}
			t.Fatalf("build %d differs from the first build", i+1)
		}
	}
}

// TestDOCXReproducible_PackageOrder: [Content_Types].xml y _rels/.rels
// abren el zip y las demás partes van por nombre, todas sin fecha;
// en styles.xml w:docDefaults y w:latentStyles siguen antes de los estilos,
// que van por w:styleId; las relaciones van por número de rId.
func TestDOCXReproducible_PackageOrder(t *testing.T) {
	dir := t.TempDir()
	writeReproduciblePNG(t, filepath.Join(dir, "logo.png"), color.RGBA{0x20, 0x40, 0x80, 0xff})
	writeReproduciblePNG(t, filepath.Join(dir, "sello.png"), color.RGBA{0x80, 0x20, 0x20, 0xff})
	data := docxReproducibleBuild(t, dir)

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		if f.ModifiedDate != 0 || f.ModifiedTime != 0 || len(f.Extra) != 0 {
			t.Errorf("%s: want no date and no extra field, got date %d, time %d, extra %x", f.Name, f.ModifiedDate, f.ModifiedTime, f.Extra)
		}
	}
	if len(names) < 2 || names[0] != "[Content_Types].xml" || names[1] != "_rels/.rels" {
		t.Fatalf("want [Content_Types].xml and _rels/.rels first, got %v", names)
	}
	if !slices.IsSorted(names[2:]) {
		t.Errorf("parts after the first two are not sorted by name: %v", names)
	}

	parts := docxZipParts(t, data)
	styles := string(parts["word/styles.xml"])
	firstStyle := strings.Index(styles, "<w:style ")
	for _, el := range []string{"<w:docDefaults>", "<w:latentStyles"} {
		if i := strings.Index(styles, el); i < 0 || i > firstStyle {
			t.Errorf("styles.xml: %s at %d, want it before the first w:style (%d)", el, i, firstStyle)
		}
	}
	var ids []string
	for _, m := range regexp.MustCompile(`<w:style [^>]*w:styleId="([^"]*)"`).FindAllStringSubmatch(styles, -1) {
		ids = append(ids, m[1])
	}
	if len(ids) < 10 || !slices.IsSorted(ids) {
		t.Errorf("styles are not sorted by w:styleId: %v", ids)
	}

	for name, b := range parts {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		var rels []string
		for _, m := range docxRelIDRe.FindAllStringSubmatch(string(b), -1) {
			rels = append(rels, m[1])
		}
		if !slices.IsSortedFunc(rels, compareRelIDs) {
			t.Errorf("%s: relationships not sorted by rId: %v", name, rels)
		}
	}
	rels := string(parts["word/_rels/document.xml.rels"])
	if !strings.Contains(rels, "header1.xml") || !strings.Contains(rels, "https://example.com/dos") {
		t.Errorf("document.xml.rels lost a relationship:\n%s", rels)
	}

	ct := string(parts["[Content_Types].xml"])
	var overrides []string
	for _, m := range docxCTPartNameRe.FindAllStringSubmatch(ct, -1) {
		overrides = append(overrides, m[1])
	}
	if !slices.IsSorted(overrides) {
		t.Errorf("[Content_Types].xml overrides not sorted: %v", overrides)
	}
	if strings.LastIndex(ct, "<Default ") > strings.Index(ct, "<Override ") {
		t.Errorf("[Content_Types].xml: the Default elements should stay before the Override ones:\n%s", ct)
	}
}

// TestDOCXReproducible_CoreHasNoTimestamp: un documento sin front matter y
// sin título no lleva la hora de la corrida en core.xml (docxgo la pone
// cuando no recibe metadatos).
func TestDOCXReproducible_CoreHasNoTimestamp(t *testing.T) {
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{{Elements: []ast.Element{ast.NewTextElement(diagnostics.NewPosition(1, 1), "Solo un párrafo.")}}}}
	parts, _ := docxPackage(t, doc, GeneratorOptions{})
	core := string(parts["docProps/core.xml"])
	if strings.Contains(core, "dcterms:created") || strings.Contains(core, "dcterms:modified") {
		t.Errorf("core.xml carries a timestamp:\n%s", core)
	}
}

// TestCanonicalContentTypes_FontDefaultAfterOverrides: con --embed-fonts,
// addContentTypeDefault agrega el Default de odttf después de los Override;
// el orden se fija igual, con los Default primero.
func TestCanonicalContentTypes_FontDefaultAfterOverrides(t *testing.T) {
	ct := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="xml" ContentType="application/xml"></Default>
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"></Default>
  <Override PartName="/word/footer1.xml" ContentType="f"></Override>
  <Override PartName="/word/document.xml" ContentType="d"></Override>
  <Override PartName="/word/header1.xml" ContentType="h"></Override>
</Types>`)
	ct, ok := addContentTypeDefault(ct, "odttf", "application/vnd.openxmlformats-officedocument.obfuscatedFont")
	if !ok {
		t.Fatal("addContentTypeDefault failed")
	}
	out, ok := canonicalDOCXPart("[Content_Types].xml", ct)
	if !ok {
		t.Fatalf("canonicalDOCXPart rejected the content types:\n%s", ct)
	}
	var order []string
	for _, m := range regexp.MustCompile(`(?:Extension|PartName)="([^"]*)"`).FindAllStringSubmatch(string(out), -1) {
		order = append(order, m[1])
	}
	if want := []string{"odttf", "rels", "xml", "/word/document.xml", "/word/footer1.xml", "/word/header1.xml"}; !slices.Equal(order, want) {
		t.Errorf("got %v, want %v\n%s", order, want, out)
	}
}

func TestSortXMLElements_RejectsForeignContentBetween(t *testing.T) {
	in := []byte(`<Types><Override PartName="/b"/><X/><Override PartName="/a"/></Types>`)
	out, ok := sortXMLElements(in, docxCTEntryRe, func(a, b string) int {
		return strings.Compare(openTagAttr(docxCTPartNameRe, a), openTagAttr(docxCTPartNameRe, b))
	})
	if ok || !bytes.Equal(out, in) {
		t.Errorf("want the input back unchanged and false, got %q, %v", out, ok)
	}
}

func TestCompareRelIDs(t *testing.T) {
	ids := []string{"rId10", "rIdX", "rId2", "rId1", "fnt1"}
	slices.SortFunc(ids, compareRelIDs)
	if want := []string{"rId1", "rId2", "rId10", "fnt1", "rIdX"}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

func docxZipParts(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		_, err = buf.ReadFrom(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = buf.Bytes()
	}
	return parts
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
