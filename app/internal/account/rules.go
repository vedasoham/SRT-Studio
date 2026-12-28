package account

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The rules match the v2 mock-ups (templates/fusion/auth.js and pin.js), word for word where a
// message is shown.

// Questions are the 8 security questions; sign-up picks 2.
var Questions = [8]string{
	"What was the name of your first pet?",
	"What was the first concert you went to?",
	"What is the name of the street you grew up on?",
	"What was the make and model of your first car?",
	"What was your childhood nickname?",
	"What is the middle name of your oldest sibling?",
	"What was the name of your first teacher?",
	"In what city did your parents meet?",
}

// FieldError is a message for one field, ready to show.
type FieldError struct {
	Field string
	Msg   string
}

func (e *FieldError) Error() string { return e.Msg }

func fieldErr(field, msg string) error { return &FieldError{field, msg} }

var userRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// CheckUser checks a username.
func CheckUser(u string) error {
	u = strings.TrimSpace(u)
	switch {
	case u == "":
		return fieldErr("user", "Choose a username.")
	case len(u) < 3:
		return fieldErr("user", "Use at least 3 characters.")
	case len(u) > 64:
		return fieldErr("user", "Use at most 64 characters.")
	case !userRe.MatchString(u):
		return fieldErr("user", "Use only letters, numbers, dots, dashes and underscores.")
	}
	return nil
}

var emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@.]+(\.[^\s@.]+)+$`)

// CheckEmail checks the sign-in email.
func CheckEmail(e string) error {
	e = strings.TrimSpace(e)
	switch {
	case e == "":
		return fieldErr("email", "Enter your email.")
	case len(e) > 254 || !emailRe.MatchString(e):
		return fieldErr("email", "Enter an email like name@example.com.")
	}
	return nil
}

// NormEmail is how an email is compared: trimmed and lower-cased.
func NormEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// a short stand-in for the leaked-password list (the same as the mock-up's)
var commonPasswords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`password passw0rd password1 mypassword 123456 1234567 12345678 123456789
		1234567890 123123 654321 111111 000000 qwerty qwerty123 qwertyuiop asdfgh asdfghjkl zxcvbnm 1q2w3e4r
		1qaz2wsx qazwsx abc123 letmein welcome welcome123 iloveyou admin administrator root toor login guest
		default changeme secret test testing monkey dragon football baseball soccer hockey sunshine princess
		master shadow superman batman trustno1 starwars whatever freedom hello charlie pokemon computer internet
		summer winter spring autumn srtstudio srt studio`) {
		commonPasswords[w] = true
	}
}

var leet = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "8", "b",
	"@", "a", "$", "s", "!", "i", "|", "l")

var edgeJunk = regexp.MustCompile(`^[\d\W_]+|[\d\W_]+$`)

// isRun: 123456789012, abcdefghijkl, and backwards
func isRun(s string) bool {
	if len(s) < 6 {
		return false
	}
	d := int(s[1]) - int(s[0])
	if d != 1 && d != -1 {
		return false
	}
	for k := 2; k < len(s); k++ {
		step := int(s[k]) - int(s[k-1])
		wrap := (d == 1 && s[k-1] == '9' && s[k] == '0') || (d == -1 && s[k-1] == '0' && s[k] == '9')
		if step != d && !wrap {
			return false
		}
	}
	return true
}

// repeated is true when s is a unit of 1-4 characters said again and again (abcabcabc).
func repeated(s string, maxUnit int) bool {
	for u := 1; u <= maxUnit && u < len(s); u++ {
		if len(s)%u == 0 && strings.Repeat(s[:u], len(s)/u) == s {
			return true
		}
	}
	return false
}

// IsCommonPassword is the "Not a common password" rule.
func IsCommonPassword(pw string) bool {
	low := strings.ToLower(pw)
	if low == "" {
		return false
	}
	if repeated(low, 4) || isRun(low) {
		return true
	}
	core := edgeJunk.ReplaceAllString(low, "")
	for _, w := range []string{low, core, leet.Replace(core)} {
		if commonPasswords[w] {
			return true
		}
		if n := len(w); n > 0 && n%2 == 0 && w[:n/2] == w[n/2:] && commonPasswords[w[:n/2]] {
			return true
		}
	}
	return false
}

// CheckPassword applies the password rules: at least 12 characters, not your email or username,
// not a common password.
func CheckPassword(pw, user, email string) error {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < 12:
		return fieldErr("password", "Use at least 12 characters.")
	case n > 256:
		return fieldErr("password", "Use at most 256 characters.")
	}
	low := strings.ToLower(pw)
	email = NormEmail(email)
	local, _, _ := strings.Cut(email, "@")
	for _, id := range []string{strings.ToLower(strings.TrimSpace(user)), email, local} {
		if len(id) >= 3 && strings.Contains(low, id) {
			return fieldErr("password", "Don't use your email or username in the password.")
		}
	}
	if IsCommonPassword(pw) {
		return fieldErr("password", "That password is too common. Choose another.")
	}
	return nil
}

// NormAnswer is how an answer is compared: NFKC, trimmed, single spaces, lower case.
func NormAnswer(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(norm.NFKC.String(s)), " "))
}

// CheckAnswer checks one security answer.
func CheckAnswer(field, a, password string) error {
	v := NormAnswer(a)
	switch {
	case v == "":
		return fieldErr(field, "Type your answer.")
	case utf8.RuneCountInString(v) < 2:
		return fieldErr(field, "Use at least 2 characters.")
	case utf8.RuneCountInString(v) > 80:
		return fieldErr(field, "Use at most 80 characters.")
	case password != "" && v == NormAnswer(password):
		return fieldErr(field, "Don't use your password as an answer.")
	}
	return nil
}

// CheckQuestions checks the 2 chosen questions (numbers 0-7).
func CheckQuestions(q [2]int) error {
	for i, x := range q {
		if x < 0 || x >= len(Questions) {
			return fieldErr([]string{"q1", "q2"}[i], "Pick a question.")
		}
	}
	if q[0] == q[1] {
		return fieldErr("q2", "Pick a different question.")
	}
	return nil
}

// PINs that are too easy to guess: one digit repeated, runs (123456, 654321, 135791), repeated pairs
// or triples (121212, 123123) and a few well-known choices.
var commonPINs = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`112233 123321 147258 147852 159357 159753 258456 789456 741852 852963
		963852 102030 010203 111222 000111 654123 121314`) {
		commonPINs[p] = true
	}
}

// IsSimplePIN is the "Not a simple pattern like 123456 or 111111" rule.
func IsSimplePIN(p string) bool {
	if len(p) != 6 {
		return false
	}
	step := (int(p[1]) - int(p[0]) + 10) % 10
	run := true
	for i := 2; i < 6; i++ {
		if (int(p[i])-int(p[i-1])+10)%10 != step {
			run = false
			break
		}
	}
	if run { // also covers one digit repeated (step 0)
		return true
	}
	if p == strings.Repeat(p[:2], 3) || p == strings.Repeat(p[:3], 2) {
		return true
	}
	return commonPINs[p]
}

// ErrPINUsedBefore is the "Not one of your last 3 PINs" rule.
var ErrPINUsedBefore = fieldErr("pin", "One of your last 3 PINs. Choose another.")

// CheckPIN checks the form of a new PIN (the history is checked against the hashes).
func CheckPIN(p string) error {
	if len(p) != 6 || strings.Trim(p, "0123456789") != "" {
		return fieldErr("pin", "Use 6 digits.")
	}
	if IsSimplePIN(p) {
		return fieldErr("pin", "Too easy to guess. Avoid repeats and runs.")
	}
	return nil
}

// ErrFieldsDiffer is used when a confirmation doesn't match.
var ErrFieldsDiffer = errors.New("the two entries don't match")
