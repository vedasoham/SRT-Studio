package secure

import (
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
)

// The printed recovery code: 24 characters from Crockford's Base32 (0-9 and A-Z without I, L, O
// and U, so it reads clearly), 120 random bits, shown as 6 groups of 4. The app never stores it;
// it only opens Wrap D.

// CodeAlphabet is Crockford's Base32.
const CodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// CodeLen is the number of characters in a recovery code.
const CodeLen = 24

var codeEnc = base32.NewEncoding(CodeAlphabet).WithPadding(base32.NoPadding)

// NewCode returns a fresh recovery code, without dashes.
func NewCode() string {
	return codeEnc.EncodeToString(Random(CodeLen * 5 / 8)) // 15 bytes = 120 bits = 24 characters
}

// FormatCode writes a code in groups of 4: 7KQ4-M9TX-2HDP-WN6R-C8JF-3VYB.
func FormatCode(code string) string {
	var b strings.Builder
	for i, r := range code {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Errors from NormalizeCode, worded for the person typing.
var (
	ErrCodeEmpty = errors.New("Type your recovery code.")
	ErrCodeU     = errors.New("Recovery codes have no U. Check that character.")
)

// CodeLengthError says how many characters were typed.
type CodeLengthError struct{ Got int }

func (e CodeLengthError) Error() string {
	return fmt.Sprintf("The code has %d characters. You've typed %d.", CodeLen, e.Got)
}

// CodeCharError names a character that can't be in a code.
type CodeCharError struct{ Char rune }

func (e CodeCharError) Error() string {
	return fmt.Sprintf("Recovery codes use only letters and digits. Check %q.", e.Char)
}

// NormalizeCode reads a typed code the forgiving way: capitals, spaces and dashes don't matter,
// O counts as 0, and I or L as 1.
func NormalizeCode(s string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r':
			continue
		case r == 'O':
			r = '0'
		case r == 'I' || r == 'L':
			r = '1'
		case r == 'U':
			return "", ErrCodeU
		case !strings.ContainsRune(CodeAlphabet, r):
			return "", CodeCharError{r}
		}
		b.WriteRune(r)
	}
	c := b.String()
	switch {
	case c == "":
		return "", ErrCodeEmpty
	case len(c) != CodeLen:
		return "", CodeLengthError{len(c)}
	}
	return c, nil
}
