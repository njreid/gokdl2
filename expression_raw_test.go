package kdl

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/njreid/gokdl2/document"
)

func parseOneExpression(t *testing.T, input string, version ParseVersion) (document.Expression, *document.Document) {
	t.Helper()
	doc, err := ParseWithOptions(strings.NewReader(input), ParseOptions{Version: version})
	if err != nil {
		t.Fatalf("parse %q: %v", input, err)
	}
	e, ok := doc.Nodes[0].Arguments[0].Value.(document.Expression)
	if !ok {
		t.Fatalf("%q: got %T", input, doc.Nodes[0].Arguments[0].Value)
	}
	return e, doc
}

// Expressions are raw: a backslash is an ordinary character.
func TestExpressionsAreRaw(t *testing.T) {
	for _, c := range []struct{ input, want string }{
		{"r `^\\d+\\.\\d+$`", `^\d+\.\d+$`},
		{"r `a\\\\b`", `a\\b`},
		{"r `C:\\`", `C:\`},
		{"r `\\n\\u{41}\\/`", `\n\u{41}\/`},
		{"r `\"\\\"\"`", `"\""`},
		{"r `a \\   b`", `a \   b`},
		{"r ``", ""},
		{"r `a # b // c /* d`", "a # b // c /* d"},
		{"r ```\n  a\\\n    b\\n\n  ```", "a\\\n  b\\n"},
		{"r ```\n  a\n  \\\n  ```", "a\n\\"},
		{"r ```\n  one `tick` two``\n  ```", "one `tick` two``"},
		{"r ```\r\n  a\r\n  b\r\n  ```\r\n", "a\nb"},
	} {
		for _, v := range []ParseVersion{ParseVersionV1, ParseVersionV2, ParseVersionAuto} {
			if got, _ := parseOneExpression(t, c.input, v); string(got) != c.want {
				t.Errorf("version %v, %q: got %q, want %q", v, c.input, got, c.want)
			}
		}
	}
}

func TestExpressionHashes(t *testing.T) {
	for _, c := range []struct{ input, want string }{
		{"r #`foo.`skewer-case` > 1`#", "foo.`skewer-case` > 1"},
		{"r ##`a`# b`##", "a`# b"},
		{"r #``a` == 1`#", "`a` == 1"},
		{"r #`plain`#", "plain"},
		{"r #```\n  a ``` b\\\n  c\n  ```#", "a ``` b\\\nc"},
		{"r (cel)#`a`b`#", "a`b"},
	} {
		got, doc := parseOneExpression(t, c.input, ParseVersionV2)
		if string(got) != c.want {
			t.Errorf("%q: got %q, want %q", c.input, got, c.want)
		}
		var b strings.Builder
		if err := GenerateWithOptions(doc, &b, GenerateOptions{Version: ParseVersionV2.tokenizerVersion()}); err != nil {
			t.Errorf("%q: %v", c.input, err)
		} else if again, _ := parseOneExpression(t, b.String(), ParseVersionV2); again != got {
			t.Errorf("%q: wrote %q", c.input, b.String())
		}
	}
	for _, input := range []string{
		"r `a", "r `a\nb`", "r #`a`", "r ##`a`#", "r #`a\"#", "r #\"a`#", "r #`a\nb`#", "r ```a```", "r #```\na\n```",
		"r ```\n    a\n  b\n    ```", "#`a`# 1", "r #`k`#=1", "r #`a`##`b`#", "r `a\\`b`",
	} {
		if _, err := ParseWithOptions(strings.NewReader(input), ParseOptions{Version: ParseVersionV2}); err == nil {
			t.Errorf("%q: expected an error", input)
		}
	}
}

// oneByte hides the length of the input, so that the scanner takes its general path.
type oneByte struct{ r io.Reader }

func (o oneByte) Read(p []byte) (int, error) { return o.r.Read(p[:1]) }

func TestExpressionFromSlowReader(t *testing.T) {
	in := "r `\\d` #`a`b`# ```\n  \\x\n  ```"
	doc, err := ParseWithOptions(oneByte{strings.NewReader(in)}, ParseOptions{Version: ParseVersionV2})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{`\d`, "a`b", `\x`} {
		if got := doc.Nodes[0].Arguments[i].Value.(document.Expression); string(got) != want {
			t.Errorf("argument %d: got %q, want %q", i, got, want)
		}
	}
}

func TestGenerateExpressionForms(t *testing.T) {
	for _, c := range []struct{ expr, v1, v2 string }{
		{`\d "x"`, "`\\d \"x\"`", "`\\d \"x\"`"},
		{"a`b", "```\na`b\n```", "#`a`b`#"},
		{"a`#b", "```\na`#b\n```", "##`a`#b`##"},
		{"`", "```\n`\n```", "```\n`\n```"},
		{"``a", "```\n``a\n```", "```\n``a\n```"},
		{"a\n`b`", "```\na\n`b`\n```", "```\na\n`b`\n```"},
		{"a```\nb", "", "#```\na```\nb\n```#"},
		{"", "``", "``"},
	} {
		for v, want := range map[ParseVersion]string{ParseVersionV1: c.v1, ParseVersionV2: c.v2} {
			n := document.NewNode()
			n.SetName("r")
			n.AddArgument(document.Expression(c.expr), "")
			var b strings.Builder
			err := GenerateWithOptions(&document.Document{Nodes: []*document.Node{n}}, &b, GenerateOptions{Version: v.tokenizerVersion()})
			if want == "" {
				if err == nil {
					t.Errorf("version %v, %q: expected an error, got %q", v, c.expr, b.String())
				}
				continue
			}
			if err != nil {
				t.Errorf("version %v, %q: %v", v, c.expr, err)
			} else if b.String() != "r "+want+"\n" {
				t.Errorf("version %v, %q: got %q, want %q", v, c.expr, b.String(), want)
			}
		}
	}
}

// Text that cannot appear literally in KDL has no escape in an expression, so writing it is an error.
func TestExpressionsThatCannotBeWritten(t *testing.T) {
	for _, expr := range []string{"a\rb", "a\r\nb", "a\x00", "a\x7f", "a\u2028b", "\u202ea", "\ufeff", "\xff", "a\n  \nb", "a\n "} {
		type config struct {
			Match document.Expression `kdl:"match"`
		}
		if out, err := Marshal(config{Match: document.Expression(expr)}); err == nil {
			t.Errorf("Marshal(%q) = %q, expected an error", expr, out)
		}
		n := document.NewNode()
		n.SetName("r")
		n.AddProperty("k", document.Expression(expr), "")
		var b strings.Builder
		if err := Generate(&document.Document{Nodes: []*document.Node{n}}, &b); err == nil || b.Len() != 0 {
			t.Errorf("Generate(%q) = %q, %v", expr, b.String(), err)
		}
	}
}

// Any text either round-trips exactly, or is refused.
func FuzzExpressionRoundTrip(f *testing.F) {
	for _, s := range []string{"", "a", "`", "``", "```", "a`#b", "#", `\`, "\\\n\\", "a\n\nb", "\n", " ", "\t", "a\n b\n", "`#`##", "```#\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, v := range []ParseVersion{ParseVersionV1, ParseVersionV2} {
			n := document.NewNode()
			n.SetName("r")
			n.AddArgument(document.Expression(s), "")
			n.AddProperty("k", document.Expression(s), "t")
			var b strings.Builder
			if err := GenerateWithOptions(&document.Document{Nodes: []*document.Node{n}}, &b, GenerateOptions{Version: v.tokenizerVersion()}); err != nil {
				continue
			}
			doc, err := ParseWithOptions(strings.NewReader(b.String()), ParseOptions{Version: v})
			if err == nil && (len(doc.Nodes) != 1 || len(doc.Nodes[0].Arguments) != 1) {
				err = errors.New("wrong shape")
			}
			if err != nil {
				t.Fatalf("version %v, %q written as %q: %v", v, s, b.String(), err)
			}
			prop, _ := doc.Nodes[0].Properties.Get("k")
			for _, val := range []*document.Value{doc.Nodes[0].Arguments[0], prop} {
				if val == nil || val.Value != document.Expression(s) {
					t.Fatalf("version %v, %q written as %q: got %v", v, s, b.String(), val)
				}
			}
		}
	})
}

// In a raw multi-line string a backslash at the end of a line does not join lines, so the next line is dedented too.
func TestRawMultiLineStringBackslashAtLineEnd(t *testing.T) {
	doc, err := ParseWithOptions(strings.NewReader("r #\"\"\"\n    a\\\n    b\n    \"\"\"#\n"), ParseOptions{Version: ParseVersionV2})
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Nodes[0].Arguments[0].Value; got != "a\\\nb" {
		t.Errorf("got %q", got)
	}
}
