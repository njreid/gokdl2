package document

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/njreid/gokdl2/internal/tokenizer"
)

// Expression is the value of a backtick-delimited expression string, a gokdl2 extension to KDL for embedding code
// such as CEL, JMESPath or SQL fragments:
//
//	rule `request.path.matches("^/v\d+/admin")`
//	deny ```
//	    request.path.startsWith("/admin")
//	      && !request.auth.mfa
//	    ```
//
// It is a distinct type from string so that callers can tell an expression from plain text. Expressions may appear
// wherever a value may (arguments and property values, with an optional type annotation), but not as node names or
// property keys.
//
// Expressions are raw: a backslash is an ordinary character, so the code inside needs no escaping. In KDL v2, hashes
// fence an expression that contains a backtick, as they do for raw strings:
//
//	rule #`foo.`skewer-case` > 1`#
//
// Triple-backtick expressions span lines and are dedented by the indentation of the closing delimiter, like KDL v2
// multi-line strings. They take hashes too.
//
// Parsed values have FlagExpression set, plus FlagMultiLine for the triple-backtick form. When generating, an
// Expression is written with backticks, in the shortest form that can hold it. A few texts cannot be written at all,
// because KDL does not allow them to appear literally (see WriteToOptions); writing one is an error.
//
// Expression strings are not part of the KDL specification, so other KDL implementations will reject documents that
// contain them.
type Expression string

func (e Expression) String() string {
	return string(e)
}

const (
	expressionQuote          = "`"
	expressionMultiLineQuote = "```"
)

// lineEndings makes every newline of a multi-line expression an LF, as KDL prescribes for multi-line strings. Without
// it, an expression from a file with CRLF line endings could not be written again.
var lineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// appendTo appends e in backticks to b. The caller must make sure that e can be written; see check.
func (e Expression) appendTo(b []byte, flag ValueFlag, hashCount int, v2 bool) []byte {
	s := string(e)
	quote := expressionQuote
	// a single-line expression must not look like the start of a multi-line one
	if flag.Has(FlagMultiLine) || strings.Contains(s, "\n") || strings.HasPrefix("`"+s+"`", expressionMultiLineQuote) ||
		(!v2 && strings.Contains(s, quote)) {
		quote = expressionMultiLineQuote
	}

	if !v2 {
		// v1 has no hashes. If they are needed even so, check has already failed; writing them makes sure that the
		// output does not parse as something else.
		hashCount = 0
	}
	hashCount = rawHashCount(s, quote, hashCount, 0)
	fence := strings.Repeat("#", hashCount)

	b = append(b, fence...)
	b = append(b, quote...)
	if quote == expressionMultiLineQuote {
		b = append(b, '\n')
		if s != "" {
			b = append(b, s...)
			b = append(b, '\n')
		}
	} else {
		b = append(b, s...)
	}
	b = append(b, quote...)
	return append(b, fence...)
}

// check returns an error if e cannot be written so that it parses back to the same text. Expressions have no escapes,
// so there is no other way to write these.
func (e Expression) check(v2 bool) error {
	s := string(e)
	if !utf8.ValidString(s) {
		return fmt.Errorf("expression %q cannot be written as KDL: it is not valid UTF-8", s)
	}
	for _, r := range s {
		if !canLiteralRune(r) || (isKDLNewline(r) && r != '\n') {
			return fmt.Errorf("expression %q cannot be written as KDL: it contains the character %U", s, r)
		}
	}
	if strings.Contains(s, "\n") {
		for _, line := range strings.Split(s, "\n") {
			if line != "" && strings.TrimSpace(line) == "" {
				return fmt.Errorf("expression %q cannot be written as KDL: it has a line with nothing but whitespace", s)
			}
		}
	}
	if !v2 && strings.Contains(s, expressionMultiLineQuote) {
		return fmt.Errorf("expression %q cannot be written as KDL v1: it contains three backticks in a row", s)
	}
	return nil
}

// checkExpressions returns an error if an argument or property of n is an expression that cannot be written.
func (n *Node) checkExpressions(version tokenizer.Version) error {
	v2 := version == tokenizer.VersionV2
	for _, arg := range n.Arguments {
		if e, ok := arg.Value.(Expression); ok {
			if err := e.check(v2); err != nil {
				return err
			}
		}
	}
	for _, p := range n.Properties.list {
		if e, ok := p.Value.Value.(Expression); ok {
			if err := e.check(v2); err != nil {
				return err
			}
		}
	}
	return nil
}
