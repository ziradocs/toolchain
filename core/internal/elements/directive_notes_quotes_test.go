package elements

import "testing"

// The quotes around the text of a one-line @notes are one pair; any other
// quote is part of the text. All the quotes at both ends used to go, so
// `""One" and "two""` lost the ones of the text and no source could keep them.
func TestNotesOneLineDropsOnePairOfQuotes(t *testing.T) {
	cases := []struct{ params, want string }{
		{`"Remember the budget"`, `Remember the budget`},
		{`Remember the budget`, `Remember the budget`},
		{`""`, ``},
		{`"`, `"`},
		{`"""`, `"`},
		{`""The whole quote""`, `"The whole quote"`},
		{`""One" and "two""`, `"One" and "two"`},
		{`"She said "yes""`, `She said "yes"`},
		{`"One" and two`, `"One" and two`},
		{`" padded "`, ` padded `},
	}
	p := &DirectiveParser{}
	for _, name := range []string{"notes", "notes:"} {
		for _, tt := range cases {
			_, params, ignored := p.parseDirectiveNameAndParams(name + " " + tt.params)
			if got := params["content"]; got != tt.want || ignored != "" {
				t.Errorf("@%s %s: content = %q, ignored %q; want %q", name, tt.params, got, ignored, tt.want)
			}
		}
	}
}
