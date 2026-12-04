package mdpp

import "testing"

func TestLatexControlSymbolsPreserveSpacingAndLiterals(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`x\,y\!z`, "x\u2009yz"},
		{`\{x\}\&\#\_\%`, "{x}&amp;#_%"},
		{`\alpha\;\beta`, "α\u2005β"},
		{`\frac{1}{2`, `\frac{1}{2`},
		{`x_{1`, `x_{1`},
	} {
		if got := renderLatexMath(tc.source); got != tc.want {
			t.Errorf("renderLatexMath(%q) = %q, want %q", tc.source, got, tc.want)
		}
	}
}
