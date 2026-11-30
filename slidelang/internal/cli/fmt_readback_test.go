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
// releer, y deja pasar lo que se relee igual (también la última lámina de un
// deck flex, que strict relee como "closing").
func TestReadsBack_NamesTheFirstChange(t *testing.T) {
	src := "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\nHola.\n\n```js\nx\n```\n\n---\n\n## Gracias\n\nfin\n"
	doc, _ := parser.New(util.NewNoop()).Parse(src, "d.slidelang")
	out, err := formatter.FormatStrict(doc)
	if err != nil {
		t.Fatalf("FormatStrict: %v", err)
	}
	if err := readsBack(doc, out, "d.slidelang", false); err != nil {
		t.Fatalf("readsBack: %v\n%s", err, out)
	}
	changed := strings.Replace(out, "x\n", "y\n", 1)
	var rb *readBackError
	if err := readsBack(doc, changed, "d.slidelang", false); !errors.As(err, &rb) || rb.Block != 1 || rb.Element != 2 || rb.NodeType != "code" {
		t.Fatalf("readsBack = %v, want block 1, element 2 (code)", err)
	}
}

// Un ::: dentro de una cerca de código en una columna de grid cierra la
// columna, y FormatStrict escribe un <<grid>> que no se relee igual. fmt lo
// rechaza en vez de escribirlo.
func TestFmt_GridColumnFenceWithColonsIsNotWritten(t *testing.T) {
	src := "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n::: grid\n::: column\n````md\n```js\n:::\n```\n````\n:::\n::: column\nB\n:::\n:::\n\n---\n\n## Dos\n\nfin\n"
	doc, _ := parser.New(util.NewNoop()).Parse(src, "d.slidelang")
	if out, err := formatter.FormatStrict(doc); err == nil && readsBack(doc, out, "d.slidelang", false) == nil {
		t.Skip("this core reads the grid back the same")
	}
	input := filepath.Join(t.TempDir(), "deck.slidelang")
	if err := os.WriteFile(input, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	err := runFmt(&FmtOptions{InputFile: input, Strict: true, Write: true})
	if err == nil || !strings.Contains(err.Error(), "does not read back as the same document") {
		t.Fatalf("runFmt = %v, want the read-back refusal", err)
	}
	if got, _ := os.ReadFile(input); string(got) != src {
		t.Errorf("fmt wrote the file:\n%s", got)
	}
}

// El context de una imagen lo infiere el parser de las líneas vecinas, y fmt
// las cambia (quita un ***, junta líneas en blanco) sin cambiar lo que se
// ve: readsBack no lo compara, y fmt escribe estos decks.
func TestFmt_ImageContextChangeIsNotARefusal(t *testing.T) {
	const head = "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n"
	cases := map[string]string{
		"m4": head + "Separador\n\n***\n\nOtro\n\n![Imagen](img.png)\n",
		"m3": head + "~~~bash\nls\n~~~\n\n![Imagen](img.png)\n\n~~~bash\nls\n~~~\n",
	}
	for name, src := range cases {
		input := filepath.Join(t.TempDir(), "deck.slidelang")
		if err := os.WriteFile(input, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		if err := runFmt(&FmtOptions{InputFile: input, Strict: true, Write: true}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
