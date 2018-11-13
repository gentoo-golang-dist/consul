package oldhcl

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	oldhclScanner "github.com/hashicorp/consul/lib/oldhcl/internal/hcl/scanner"
	oldhclStrconv "github.com/hashicorp/consul/lib/oldhcl/internal/hcl/strconv"
	oldToken "github.com/hashicorp/consul/lib/oldhcl/internal/hcl/token"
)

// MaybeCorrectMultilineStrings will return a nonempty string if the input byte
// slice was corrected. If no such correction occurs it will just return an
// empty string.
func MaybeCorrectMultilineStrings(in string) string {
	b := []byte(in)
	if !isHCL(b) { // this only corrects HCL
		return ""
	}

	corrected := correctMultlineStrings(b)
	return string(corrected)
}

// correctMultilineStrings will return a nonempty byte slice if the input byte
// slice was corrected. If no such correction occurs it will just return an
// empty byte slice.
func correctMultlineStrings(v []byte) (corrected []byte) {
	sc := oldhclScanner.New(v)
	sc.Error = func(pos oldToken.Pos, msg string) { /*swallow*/ }

	var (
		changed bool
		buf     bytes.Buffer
	)
	for sc.ErrorCount == 0 {
		tok := sc.Scan()
		if tok.Type == oldToken.EOF {
			break
		}
		if tok.Type != oldToken.STRING || strings.Index(tok.Text, "\n") == -1 {
			buf.WriteString(tok.Text)
			continue
		}

		// This is awful, but handle the situation where someone wrote a
		// sentinel policy with "\nEOF\n" in the middle, which would go awry if
		// we tried to put that into a heredoc expecting EOF to terminate.
		search := "\nEOF\n"
		for i := 0; strings.Index(tok.Text, search) != -1; i++ {
			search = "\nCONSUL_EOF_" + strconv.Itoa(i) + "\n"
		}
		search = search[1:] // strip leading newline

		// This token is old and wrong:
		//   type=STRING, pos=8:10, json=false,
		//   text="
		//     \"import \\\"strings\\\"\n\t\t\tmain = rule { strings.has_prefix(value, \\\"magic\\\") }\"
		//   "
		//   text=[[
		//     "import \"strings\"
		// 			main = rule { strings.has_prefix(value, \"magic\") }"
		//   ]]
		// It needs to be emitted as a heredoc:
		//   type=HEREDOC, pos=8:10, json=false,
		//   text="
		//     <<EOF\n\t\t\timport \"strings\"\n\t\t\tmain = rule { strings.has_prefix(value,\"magic\") }\nEOF\n
		//   "
		//   text=[[
		//     <<EOF
		// 			import "strings"
		// 			main = rule { strings.has_prefix(value,"magic") }
		//     EOF
		//   ]]
		unquote, err := oldhclStrconv.Unquote(tok.Text)
		if err != nil {
			buf.WriteString(tok.Text)
			continue
		}

		buf.WriteString("<<")
		buf.WriteString(search)
		buf.WriteString(unquote)
		buf.WriteString("\n")
		buf.WriteString(search)
		changed = true
	}

	if sc.ErrorCount > 0 || !changed {
		return nil
	}

	return buf.Bytes()
}

// this is an inlined variant of hcl.lexMode()
func isHCL(v []byte) bool {
	var (
		r      rune
		w      int
		offset int
	)

	for {
		r, w = utf8.DecodeRune(v[offset:])
		offset += w
		if unicode.IsSpace(r) {
			continue
		}
		if r == '{' {
			return false
		}
		break
	}

	return true
}
