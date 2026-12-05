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

func TestLatexUnicodeMathAtoms(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"x_1^2", "x<sub>1</sub><sup>2</sup>"},
		{"α_β^2", "α<sub>β</sub><sup>2</sup>"},
		{"π^{角度}", "π<sup>角度</sup>"},
		{"e\u0301_{δ}", "e\u0301<sub>δ</sub>"},
	} {
		if got := renderLatexMath(tc.source); got != tc.want {
			t.Errorf("renderLatexMath(%q) = %q, want %q", tc.source, got, tc.want)
		}
	}
}
