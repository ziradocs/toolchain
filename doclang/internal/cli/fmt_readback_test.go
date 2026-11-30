// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/formatter"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// readsBack dice por nombre el primer bloque y elemento que cambian al
// releer, y deja pasar lo que se relee igual.
func TestReadsBack_NamesTheFirstChange(t *testing.T) {
	doc, _ := parser.New(util.NewNoop()).ParseDocument("# Uno\n\nHola.\n\n```js\nx\n```\n", "d.doclang")
	out, err := formatter.FormatDocument(doc)
	if err != nil {
		t.Fatalf("FormatDocument: %v", err)
	}
	if err := readsBack(doc, out, "d.doclang", true); err != nil {
		t.Fatalf("readsBack: %v\n%s", err, out)
	}
	changed := strings.Replace(out, "x\n", "y\n", 1)
	var rb *readBackError
	if err := readsBack(doc, changed, "d.doclang", true); !errors.As(err, &rb) || rb.Block != 1 || rb.Element != 2 || rb.NodeType != "code" {
		t.Fatalf("readsBack = %v, want block 1, element 2 (code)", err)
	}
}

// Un ::: dentro de una cerca de código en una columna de grid cierra la
// columna, y fmt --strict escribe un <<grid>> que no se relee igual. fmt lo
// rechaza en vez de escribirlo.
func TestFmt_GridColumnFenceWithColonsIsNotWritten(t *testing.T) {
	src := "# Uno\n\n::: grid\n::: column\n````md\n```js\n:::\n```\n````\n:::\n::: column\nB\n:::\n:::\n\nfin\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
	if out, err := formatter.FormatDocumentStrict(doc); err == nil && readsBack(doc, out, "d.doclang", true) == nil {
		t.Skip("this core reads the grid back the same")
	}
	input := filepath.Join(t.TempDir(), "doc.doclang")
	if err := os.WriteFile(input, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	err := runFmt(&fmtOptions{inputFile: input, strict: true, strictSet: true, write: true})
	if err == nil || !strings.Contains(err.Error(), "does not read back as the same document") {
		t.Fatalf("runFmt = %v, want the read-back refusal", err)
	}
	if got, _ := os.ReadFile(input); string(got) != src {
		t.Errorf("fmt wrote the file:\n%s", got)
	}
}

// El context de una imagen lo infiere el parser de las líneas vecinas, y fmt
// las cambia (quita un ***, junta líneas en blanco) sin cambiar lo que se
// ve: readsBack no lo compara, y fmt escribe estos documentos.
func TestFmt_ImageContextChangeIsNotARefusal(t *testing.T) {
	cases := map[string]string{
		"m4": "Separador\n\n***\n\nOtro\n\n![Imagen](img.png)\n",
		"m3": "~~~bash\nls\n~~~\n\n![Imagen](img.png)\n\n~~~bash\nls\n~~~\n",
	}
	for name, src := range cases {
		for _, strict := range []bool{false, true} {
			input := filepath.Join(t.TempDir(), "doc.doclang")
			if err := os.WriteFile(input, []byte(src), 0644); err != nil {
				t.Fatal(err)
			}
			if err := runFmt(&fmtOptions{inputFile: input, strict: strict, strictSet: strict, write: true}); err != nil {
				t.Errorf("%s (strict %v): %v", name, strict, err)
			}
		}
	}
}
