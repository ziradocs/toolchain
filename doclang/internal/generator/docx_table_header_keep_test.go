package generator

import (
	"strings"
	"testing"
)

// With an unbreakable header at the bottom of a page, alone or with an
// unbreakable first row, LibreOffice drew none of the rows below. The header
// goes to the next page with the first row, and that row may split. The first
// row also goes with the second: the table is short (see docx_keep.go).
func TestDOCXTableHeader_StaysWithFirstRow(t *testing.T) {
	doc, _ := generateDocxFromSource(t, "# T\n\n| a | b |\n|---|---|\n| 1 | 2 |\n| 3 | 4 |\n", GeneratorOptions{Theme: "professional"})
	tables := docxDataTables(doc)
	if len(tables) != 1 {
		t.Fatalf("want 1 table, got %d", len(tables))
	}
	rows := docxRowPattern.FindAllString(tables[0].xml, -1)
	if len(rows) != 3 {
		t.Fatalf("want 3 rows, got %d", len(rows))
	}
	for i, want := range []struct {
		keepNext  int
		cantSplit bool
	}{{2, true}, {2, false}, {0, true}} {
		if got := strings.Count(rows[i], "<w:keepNext"); got != want.keepNext {
			t.Errorf("row %d: keepNext in %d cells, want %d", i, got, want.keepNext)
		}
		if got := strings.Contains(rows[i], "<w:cantSplit"); got != want.cantSplit {
			t.Errorf("row %d: cantSplit = %v, want %v", i, got, want.cantSplit)
		}
	}
}
