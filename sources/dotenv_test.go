package sources

import "testing"

func TestParseDotEnvValue(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{`"demo#value" # comment`, "demo#value"},
		{`'demo#value'`, "demo#value"},
		{`demo\#value# comment`, "demo#value"},
		{`demo\\# comment`, `demo\`},
		{`O'Connor # comment`, "O'Connor"},
		{`"line\nnext"`, "line\nnext"},
	} {
		got, err := parseDotEnvValue(test.input)
		if err != nil || got != test.want {
			t.Errorf("parse %q = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
	for _, input := range []string{`"unclosed`, `'unclosed`, `"value"junk`} {
		if got, err := parseDotEnvValue(input); err == nil {
			t.Errorf("parse %q = %q, want an error", input, got)
		}
	}
}
