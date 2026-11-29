// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
)

// linkedCoreIsPublished dice si el core enlazado es una versión publicada
// (del caché de módulos, como en el job build-test de CI) y no el del árbol
// (go.work, como en workspace-integration). Las versiones publicadas hasta
// v2.62.0 conservan el "\r" de CRLF en el contenido de los bloques de código;
// la prueba de abajo es del arreglo, así que corre contra el core del árbol.
func linkedCoreIsPublished() bool {
	pc := reflect.ValueOf(parser.New).Pointer()
	file, _ := runtime.FuncForPC(pc).FileLine(pc)
	return strings.Contains(filepath.ToSlash(file), "go.ziradocs.com/core/v2@")
}

// Un documento con CRLF da un DOCX sin ningún "&#xD;": el "\r" de cada línea
// es parte del final de línea, no del texto del código. Hasta core v2.62.0
// cada línea con texto de un bloque de código terminaba en "&#xD;" dentro de
// su <w:t>, en flex y en strict, y también el texto de un <<column>> sin
// typed. El DOCX es el mismo que el de la versión LF.
func TestBuild_CRLFDocxHasNoCarriageReturns(t *testing.T) {
	if linkedCoreIsPublished() {
		t.Skip("el core publicado enlazado todavía conserva el \\r de CRLF; esta prueba corre contra el core del árbol")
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
