// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
)

// publishedCoreVersion es la versión del core enlazado si es un módulo
// publicado (del caché de módulos, como en el job build-test de CI), o "" si
// es el del árbol (go.work, como en workspace-integration). No sale de
// debug.ReadBuildInfo: en un binario de prueba esa información no trae las
// dependencias. Sale de la ruta del código de parser.New, que en el caché de
// módulos lleva "go.ziradocs.com/core/v2@vX.Y.Z", también con -trimpath.
func publishedCoreVersion() string {
	pc := reflect.ValueOf(parser.New).Pointer()
	file, _ := runtime.FuncForPC(pc).FileLine(pc)
	if m := publishedCorePath.FindStringSubmatch(filepath.ToSlash(file)); m != nil {
		return m[1]
	}
	return ""
}

var publishedCorePath = regexp.MustCompile(`go\.ziradocs\.com/core/v2@(v([0-9]+)\.([0-9]+)\.[0-9]+[^/]*)/`)

// coreWithoutCRLFFix dice si version (de publishedCoreVersion) es un core
// publicado sin el arreglo: hasta v2.62.x cada línea de un bloque de código
// de una fuente CRLF conservaba su "\r". El arreglo sale en v2.63.0.
func coreWithoutCRLFFix(version string) bool {
	m := publishedCorePath.FindStringSubmatch("go.ziradocs.com/core/v2@" + version + "/")
	if version == "" || m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	return major < 2 || major == 2 && minor < 63
}

// Un documento con CRLF da un DOCX sin ningún "&#xD;": el "\r" de cada línea
// es parte del final de línea, no del texto del código. Hasta core v2.62.0
// cada línea con texto de un bloque de código terminaba en "&#xD;" dentro de
// su <w:t>, en flex y en strict, y también el texto de un <<column>> sin
// typed. El DOCX es el mismo que el de la versión LF.
func TestBuild_CRLFDocxHasNoCarriageReturns(t *testing.T) {
	// Contra el core del árbol corre siempre, para que falle si el arreglo
	// se rompe; contra un core publicado anterior al arreglo se salta.
	if v := publishedCoreVersion(); coreWithoutCRLFFix(v) {
		t.Skipf("el core publicado enlazado (%s) es anterior al arreglo y conserva el \\r de CRLF", v)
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

func TestCoreWithoutCRLFFix(t *testing.T) {
	for v, want := range map[string]bool{
		"":                                      false, // core del árbol
		"v2.62.0":                               true,
		"v2.62.1":                               true,
		"v2.1.1":                                true,
		"v2.63.0":                               false,
		"v2.63.0-0.20261201000000-0123456789ab": false,
		"v2.64.2":                               false,
	} {
		if got := coreWithoutCRLFFix(v); got != want {
			t.Errorf("coreWithoutCRLFFix(%q) = %v, want %v", v, got, want)
		}
	}
}
