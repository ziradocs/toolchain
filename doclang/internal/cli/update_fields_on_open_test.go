// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Documento con índice y pie con numeración: los tres campos que Word marca
// para actualizar al abrir (TOC, PAGE y NUMPAGES).
const updateFieldsFixture = `---
title: Campos
footer:
  enabled: true
  page_numbers:
    enabled: true
---
# Introduction

Intro text.

# Real Section

Content here.
`

// buildDOCXParts construye el fixture a DOCX con las banderas dadas y
// devuelve todas las partes del zip (nombre de parte a contenido).
func buildDOCXParts(t *testing.T, extraArgs ...string) map[string]string {
	t.Helper()
	tmpDir := t.TempDir()
	docPath := filepath.Join(tmpDir, "doc.md")
	if err := os.WriteFile(docPath, []byte(updateFieldsFixture), 0644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(tmpDir, "out")
	cmd := NewBuildCommand(nil, nil, nil, nil, nil)
	cmd.SetArgs(append([]string{docPath, "--format", "docx", "--toc", "--output", outDir}, extraArgs...))
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	return readDOCXParts(t, filepath.Join(outDir, "doc.docx"))
}

func readDOCXParts(t *testing.T, path string) map[string]string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	parts := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = string(b)
	}
	return parts
}

// TestBuild_UpdateFieldsOnOpenDefaultKeepsMarks: por defecto, y con la
// bandera en true, se conservan las tres marcas: una del índice en
// document.xml y dos del pie (PAGE y NUMPAGES) en footer1.xml.
func TestBuild_UpdateFieldsOnOpenDefaultKeepsMarks(t *testing.T) {
	for _, args := range [][]string{nil, {"--update-fields-on-open"}, {"--update-fields-on-open=true"}} {
		parts := buildDOCXParts(t, args...)
		if n := strings.Count(parts["word/document.xml"], `w:dirty="true"`); n != 1 {
			t.Errorf("args %v: document.xml: want 1 w:dirty (TOC), got %d", args, n)
		}
		if n := strings.Count(parts["word/footer1.xml"], `w:dirty="true"`); n != 2 {
			t.Errorf("args %v: footer1.xml: want 2 w:dirty (PAGE, NUMPAGES), got %d", args, n)
		}
	}
}

// TestBuild_UpdateFieldsOnOpenFalseLeavesFieldsClean: con =false ninguna
// parte del zip lleva w:dirty ni settings.xml pide updateFields, pero el
// índice y el pie siguen siendo campos completos con su resultado.
func TestBuild_UpdateFieldsOnOpenFalseLeavesFieldsClean(t *testing.T) {
	parts := buildDOCXParts(t, "--update-fields-on-open=false")
	for name, content := range parts {
		if strings.Contains(content, "w:dirty") {
			t.Errorf("%s: found w:dirty with --update-fields-on-open=false", name)
		}
	}
	if strings.Contains(parts["word/settings.xml"], "w:updateFields") {
		t.Errorf("word/settings.xml: found w:updateFields")
	}

	xml := parts["word/document.xml"]
	begin := strings.Index(xml, `w:fldCharType="begin"`)
	instr := strings.Index(xml, "TOC \\o")
	sep := strings.Index(xml, `w:fldCharType="separate"`)
	entry := strings.Index(xml, "<w:t>1. Introduction</w:t>")
	end := strings.Index(xml, `w:fldCharType="end"`)
	if begin < 0 || instr < begin || sep < instr || entry < sep || end < entry {
		t.Errorf("TOC field incomplete (begin %d, instr %d, sep %d, entry %d, end %d)", begin, instr, sep, entry, end)
	}

	footer := parts["word/footer1.xml"]
	// La instrucción completa: "PAGE" a secas también aparece dentro de NUMPAGES.
	for _, code := range []string{"PAGE", "NUMPAGES"} {
		if n := strings.Count(footer, ">"+code+"</w:instrText>"); n != 1 {
			t.Errorf("footer1.xml: want 1 %s field, got %d", code, n)
		}
	}
	if n := strings.Count(footer, `w:fldCharType="begin"`); n != 2 {
		t.Errorf("footer1.xml: want 2 complete fields, got %d begins", n)
	}
	if n := strings.Count(footer, `<w:t>1</w:t>`); n != 2 {
		t.Errorf("footer1.xml: want the provisional result \"1\" in both fields, got %d", n)
	}
}

// TestBuild_UpdateFieldsOnOpenFalseIgnoredByHTML: la bandera es solo de
// DOCX, así que el HTML sale idéntico con y sin ella (salvo el nonce del CSP,
// que el generador sortea en cada build).
func TestBuild_UpdateFieldsOnOpenFalseIgnoredByHTML(t *testing.T) {
	nonce := regexp.MustCompile(`nonce-[^']+'|nonce="[^"]+"`)
	norm := func(s string) string { return nonce.ReplaceAllString(s, "nonce") }
	with := norm(buildHTML(t, updateFieldsFixture, "--toc", "--update-fields-on-open=false"))
	without := norm(buildHTML(t, updateFieldsFixture, "--toc"))
	if with != without {
		t.Errorf("html differs with --update-fields-on-open=false (%d vs %d bytes)", len(with), len(without))
	}
}
