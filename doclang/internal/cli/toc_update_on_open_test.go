// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tocUpdateFixture = "# Introduction\n\nIntro text.\n\n# Real Section\n\nContent here.\n"

// buildDOCXDocumentXML construye el fixture a DOCX con las banderas dadas y
// devuelve word/document.xml.
func buildDOCXDocumentXML(t *testing.T, extraArgs ...string) string {
	t.Helper()
	tmpDir := t.TempDir()
	docPath := filepath.Join(tmpDir, "doc.md")
	if err := os.WriteFile(docPath, []byte(tocUpdateFixture), 0644); err != nil {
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
	r, err := zip.OpenReader(filepath.Join(outDir, "doc.docx"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	for _, f := range r.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rc.Close() }()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Fatal("word/document.xml not found")
	return ""
}

func TestBuild_TOCUpdateOnOpenDefaultMarksFieldDirty(t *testing.T) {
	for _, args := range [][]string{nil, {"--toc-update-on-open"}} {
		if xml := buildDOCXDocumentXML(t, args...); !strings.Contains(xml, `w:dirty="true"`) {
			t.Errorf("args %v: TOC field must be dirty by default", args)
		}
	}
}

func TestBuild_TOCUpdateOnOpenFalseLeavesFieldClean(t *testing.T) {
	xml := buildDOCXDocumentXML(t, "--toc-update-on-open=false")
	if strings.Contains(xml, "w:dirty") {
		t.Errorf("found w:dirty with --toc-update-on-open=false")
	}
	begin := strings.Index(xml, `w:fldCharType="begin"`)
	instr := strings.Index(xml, "TOC \\o")
	sep := strings.Index(xml, `w:fldCharType="separate"`)
	entry := strings.Index(xml, "<w:t>Introduction</w:t>")
	end := strings.Index(xml, `w:fldCharType="end"`)
	if begin < 0 || instr < begin || sep < instr || entry < sep || end < entry {
		t.Errorf("TOC field incomplete (begin %d, instr %d, sep %d, entry %d, end %d)", begin, instr, sep, entry, end)
	}
}

func TestBuild_TOCUpdateOnOpenFalseIgnoredByHTML(t *testing.T) {
	// Debe construir sin error ni cambiar nada: la bandera es solo de DOCX.
	_ = buildHTML(t, tocUpdateFixture, "--toc", "--toc-update-on-open=false")
}
