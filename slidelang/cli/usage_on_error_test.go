package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestErrorsDoNotPrintTheHelp(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"build", "no-such-file.slidelang"}, "no-such-file"},
		{[]string{"build", "--no-such-flag"}, "Run 'slidelang build --help' for usage"},
		{[]string{"no-such-command"}, "unknown command"},
	} {
		cmd := NewRootCommand(Options{})
		silenceUsageOnError(cmd)
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(tc.args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: error %v, want it to contain %q", tc.args, err, tc.want)
		}
		if out.Len() > 0 {
			t.Errorf("%v: Execute prints the error itself, but the command wrote %q", tc.args, out.String())
		}
	}
}
