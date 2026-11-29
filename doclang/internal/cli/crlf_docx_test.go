// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
)

// linkedCoreReadsCRLFAsLF dice si el core enlazado lee los finales de línea
// CRLF como LF también en el contenido de un bloque de código. Hasta core
// v2.62.0 cada línea conservaba su "\r"; contra ese core (el publicado, en el
// job build-test de CI) la prueba de abajo se salta, y contra el core del
// árbol o uno publicado con el arreglo corre.
func linkedCoreReadsCRLFAsLF() bool {
	doc, _ := parser.New(nil).ParseDocument("# A\r\n\r\n```\r\nx\r\ny\r\n```\r\n", "")
	if doc == nil || len(doc.ContentBlocks) == 0 {
		return false
	}
	for _, el := range doc.ContentBlocks[0].Elements {
		if code, ok := el.(*ast.CodeElement); ok {
			return code.Content == "x\ny"
		}
	}
	return false
}

// Un documento con CRLF da un DOCX sin ningún "&#xD;": el "\r" de cada línea
// es parte del final de línea, no del texto del código. Hasta core v2.62.0
// cada línea con texto de un bloque de código terminaba en "&#xD;" dentro de
// su <w:t>, en flex y en strict, y también el texto de un <<column>> sin
// typed. El DOCX es el mismo que el de la versión LF.
func TestBuild_CRLFDocxHasNoCarriageReturns(t *testing.T) {
	if !linkedCoreReadsCRLFAsLF() {
		t.Skip("el core enlazado todavía conserva el \\r de CRLF en el contenido del código")
	}
	const flex = "---\ntitle: T\n---\n\n# Código\n\n```go\nx := 1\n\ny := 2\n```\n\n" +
		":::code-group\n```go\na := 1\n```\n```python\nb = 2\n```\n:::\n\nFin.\n"
	const strict = "---\nmode: strict\ntitle: T\n---\n\nSECTION \"Código\"\n\n  CODE go\n    x := 1\n\n    y := 2\n\n" +
		"  <<grid>>\n  <<column>>\n  Prosa uno.\n  Prosa dos.\n  <<column typed>>\n    TEXT\n      Otra.\n  <<end>>\n"
	for name, lf := range map[string]string{"flex": flex, "strict": strict} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			build := func(variant, src string) string {
				t.Helper()
				in := filepath.Join(dir, variant+".doclang")
				if err := os.WriteFile(in, []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
				out := filepath.Join(dir, "out-"+variant)
				runBuild(t, in, "--format", "docx", "--output", out, "--no-network", "--chromium-path", "/bin/false")
				return docxDocumentXML(t, filepath.Join(out, variant+".docx"))
			}
			lfXML := build("lf", lf)
			crlfXML := build("crlf", strings.ReplaceAll(lf, "\n", "\r\n"))
			if !strings.Contains(lfXML, "x := 1") {
				t.Fatalf("el DOCX no tiene el código:\n%s", lfXML)
			}
			if strings.Contains(crlfXML, "&#xD;") || strings.Contains(crlfXML, "\r") {
				t.Errorf("el DOCX de la fuente CRLF tiene un \\r")
			}
			if crlfXML != lfXML {
				t.Errorf("el DOCX de la fuente CRLF difiere del de LF")
			}
		})
	}
}
