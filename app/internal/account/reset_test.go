package account

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"srtstudio/internal/vault"
)

const mailCfg = `{"host":"mail.example.com","port":587}`

// resetReady signs up, saves a mail account, signs out and starts again: ready for Forgot password.
func resetReady(t *testing.T) (*env, string) {
	e := newEnv(t)
	v := e.signUp()
	id := ok(v.Put("server", "", server{"lab-1", "s3cret"}))
	if err := e.m.SetMailAccount(v, pw, []byte(mailCfg), "mail-pass"); err != nil {
		t.Fatal(err)
	}
	v.Close()
	if err := e.m.SignOut(); err != nil {
		t.Fatal(err)
	}
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("gate %v", g)
	}
	return e, id
}

func TestResetLinkWorksOnceFor15Minutes(t *testing.T) {
	e, id := resetReady(t)
	r := ok(e.m.Recover(email, answers, ""))
	l := ok(r.NewLink())
	if len(l.Token) != 43 || len(l.Code) != 6 || !l.Expires.Equal(e.clk.now().Add(LinkLifetime)) {
		t.Fatalf("link %q code %q expires %v", l.Token, l.Code, l.Expires)
	}
	if tok, okk := ParseLink(" " + strings.ToUpper(LinkScheme) + "://reset/" + l.Token + "/ "); !okk || tok != l.Token {
		t.Fatalf("ParseLink: %q %v", tok, okk)
	}
	for _, bad := range []string{"", "srtstudio://reset/", "srtstudio://reset/abc", "https://reset/" + l.Token,
		"srtstudio://other/" + l.Token, "srtstudio://reset/" + l.Token + "x"} {
		if _, okk := ParseLink(bad); okk {
			t.Fatalf("ParseLink accepted %q", bad)
		}
	}
	// the token and code are not in the data file; only their checks are
	b := ok(os.ReadFile(e.path))
	if w, err := os.ReadFile(e.path + "-wal"); err == nil {
		b = append(b, w...)
	}
	if bytes.Contains(b, []byte(l.Token)) {
		t.Fatal("token stored as is")
	}
	// one link a minute
	var wl *WaitLinkError
	if _, err := r.NewLink(); !errors.As(err, &wl) {
		t.Fatalf("second link at once: %v", err)
	}
	e.clk.add(61 * time.Second)
	l2 := ok(r.NewLink())
	if err := e.m.LinkState(l.Token); !errors.Is(err, ErrLinkGone) {
		t.Fatalf("replaced link: %v", err)
	}
	if err := r.OpenLink(l.Token); !errors.Is(err, ErrLinkGone) || r.Linked() {
		t.Fatalf("old link opened: %v", err)
	}
	if err := e.m.LinkState(l2.Token); err != nil {
		t.Fatal(err)
	}
	// after 15 minutes it is expired
	e.clk.add(LinkLifetime)
	if err := r.OpenLink(l2.Token); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expired link: %v", err)
	}
	if err := r.OpenCode(l2.Code); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expired code: %v", err)
	}
	l3 := ok(r.NewLink())
	if err := r.OpenLink(l3.Token); err != nil {
		t.Fatal(err)
	}
	if err := r.SetPassword("another long passphrase", "582941"); err != nil {
		t.Fatal(err)
	}
	// once: the link is gone, and the reset is finished
	if err := e.m.LinkState(l3.Token); !errors.Is(err, ErrLinkGone) {
		t.Fatalf("used link: %v", err)
	}
	if _, err := r.NewLink(); !errors.Is(err, ErrResetFinished) {
		t.Fatalf("finished reset made a link: %v", err)
	}
	v := ok(ok(ok(e.m.SignIn(email, "another long passphrase")).PIN("582941")).Vault())
	if got := ok(vault.Get[server](v, "server", id)); got.Value.Password != "s3cret" {
		t.Fatal("saved login lost")
	}
}

func TestResetCodeHasFiveTries(t *testing.T) {
	e, _ := resetReady(t)
	r := ok(e.m.Recover(email, [2]string{}, e.code))
	l := ok(r.NewLink())
	wrong := "000000"
	if l.Code == wrong {
		wrong = "111111"
	}
	if err := r.OpenCode("12 34"); err == nil || errors.As(err, new(*WrongCodeError)) {
		t.Fatalf("a typing slip counted: %v", err)
	}
	for left := MaxCodeTries - 1; left >= 1; left-- {
		var we *WrongCodeError
		if err := r.OpenCode(wrong); !errors.As(err, &we) || we.Left != left {
			t.Fatalf("want %d left: %v", left, err)
		}
	}
	if err := r.OpenCode(wrong); !errors.Is(err, ErrCodeSpent) {
		t.Fatalf("5th wrong code: %v", err)
	}
	if err := r.OpenCode(l.Code); !errors.Is(err, ErrLinkGone) {
		t.Fatalf("spent link still works: %v", err)
	}
	if err := r.OpenLink(l.Token); !errors.Is(err, ErrLinkGone) {
		t.Fatalf("spent link opened: %v", err)
	}
	e.clk.add(LinkGap)
	l2 := ok(r.NewLink())
	if err := r.OpenCode(l2.Code[:3] + " " + l2.Code[3:]); err != nil || !r.Linked() {
		t.Fatalf("right code: %v", err)
	}
}

func TestResetNeedsAMailAccountAndAFewLinks(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	v.Close()
	e.m.SignOut()
	e.gate()
	r := ok(e.m.Recover(email, answers, ""))
	if _, err := r.NewLink(); !errors.Is(err, ErrNoMailAccount) {
		t.Fatalf("no mail account: %v", err)
	}
	if err := r.SetPassword("another long passphrase", "582941"); !errors.Is(err, ErrLinkNeeded) {
		t.Fatalf("reset without a link: %v", err)
	}

	e2, _ := resetReady(t)
	r2 := ok(e2.m.Recover(email, answers, ""))
	for i := 0; i < MaxLinks; i++ {
		ok(r2.NewLink())
		e2.clk.add(LinkGap)
	}
	if _, err := r2.NewLink(); !errors.Is(err, ErrTooManyLinks) {
		t.Fatalf("6th link: %v", err)
	}
	r2.Cancel()
	if err := r2.OpenCode("123456"); !errors.Is(err, ErrResetFinished) {
		t.Fatalf("cancelled reset: %v", err)
	}
}

func TestMailAccountNeedsThePassword(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	if b := ok(e.m.MailAccount()); b != nil {
		t.Fatal("mail account before set-up")
	}
	var wp *WrongPasswordError
	if err := e.m.SetMailAccount(v, "not my password", []byte(mailCfg), "mail-pass"); !errors.As(err, &wp) {
		t.Fatalf("wrong password: %v", err)
	}
	var fe *FieldError
	if err := e.m.SetMailAccount(v, pw, []byte(mailCfg), ""); !errors.As(err, &fe) || fe.Field != "mail_password" {
		t.Fatalf("no mail password: %v", err)
	}
	if err := e.m.SetMailAccount(v, pw, []byte(mailCfg), "mail-pass"); err != nil {
		t.Fatal(err)
	}
	if err := e.m.SetMailAccount(v, pw, []byte(`{"host":"smtp.example.com","port":465}`), ""); err != nil {
		t.Fatal(err) // an empty mail password keeps the saved one
	}
	if got := string(ok(e.m.MailAccount())); !strings.Contains(got, "smtp.example.com") {
		t.Fatalf("mail account %q", got)
	}
	if got := ok(e.m.MailPassword()); got != "mail-pass" {
		t.Fatalf("mail password %q", got)
	}
	if err := e.m.MarkMailTested(v); err != nil {
		t.Fatal(err)
	}
	in := ok(e.m.Info())
	if !in.MailSet || !in.MailTested.Equal(e.clk.now()) {
		t.Fatalf("info %+v", in)
	}
	b := ok(os.ReadFile(e.path))
	if w, err := os.ReadFile(e.path + "-wal"); err == nil {
		b = append(b, w...)
	}
	if bytes.Contains(b, []byte("smtp.example.com")) || bytes.Contains(b, []byte("mail-pass")) {
		t.Fatal("mail account readable in the data file")
	}
	// readable while signed out, and on a fresh start
	v.Close()
	e.m.SignOut()
	e.gate()
	if got := string(ok(e.m.MailAccount())); !strings.Contains(got, "smtp.example.com") {
		t.Fatalf("signed out: %q", got)
	}
	// but never changed without the open vault
	if err := e.m.SetMailAccount(v, pw, []byte(mailCfg), "x"); !errors.Is(err, vault.ErrClosed) {
		t.Fatalf("set with a closed vault: %v", err)
	}
}

func TestChangePasswordEndsTheSignIn(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	id := ok(v.Put("server", "", server{"lab-1", "s3cret"}))
	var wp *WrongPasswordError
	if err := e.m.ChangePassword(v, "not my password", "another long passphrase"); !errors.As(err, &wp) || wp.Left != FreeWrongPw-1 {
		t.Fatalf("wrong current password: %v", err)
	}
	if err := e.m.ChangePassword(v, pw, pw); err == nil {
		t.Fatal("same password accepted")
	}
	if err := e.m.ChangePassword(v, pw, "password123"); err == nil {
		t.Fatal("common password accepted")
	}
	if err := e.m.ChangePassword(v, pw, "another long passphrase"); err != nil {
		t.Fatal(err)
	}
	if ok(e.m.load()).WrongPw != 0 {
		t.Fatal("wrong count not reset")
	}
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("after a password change: %v", g)
	}
	if _, err := e.m.SignIn(email, pw); err == nil {
		t.Fatal("old password works")
	}
	v = ok(ok(ok(e.m.SignIn(email, "another long passphrase")).PIN(pin)).Vault())
	if got := ok(vault.Get[server](v, "server", id)); got.Value.Password != "s3cret" {
		t.Fatal("saved login lost")
	}
}

func TestChangeEmailAndQuestions(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	if err := e.m.ChangeEmail(v, pw, " You@Example.com"); err == nil {
		t.Fatal("same email accepted")
	}
	if err := e.m.ChangeEmail(v, "not my password", "me@example.org"); !errors.As(err, new(*WrongPasswordError)) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := e.m.ChangeEmail(v, pw, "Me@Example.org"); err != nil {
		t.Fatal(err)
	}
	if got := ok(e.m.Info()).Email; got != "me@example.org" {
		t.Fatalf("email %q", got)
	}
	newAnswers := [2]string{"Blue Moon", "Hilltop Road"}
	if err := e.m.ChangeQuestions(v, pw, [2]int{2, 2}, newAnswers); err == nil {
		t.Fatal("same question twice accepted")
	}
	if err := e.m.ChangeQuestions(v, pw, [2]int{2, 4}, [2]string{"x", "ok answer"}); err == nil {
		t.Fatal("1-character answer accepted")
	}
	if err := e.m.ChangeQuestions(v, pw, [2]int{2, 4}, newAnswers); err != nil {
		t.Fatal(err)
	}
	if q := ok(e.m.Info()).QuestionIDs; q != [2]int{2, 4} {
		t.Fatalf("questions %v", q)
	}
	v.Close()
	e.m.SignOut()
	e.gate()
	if _, err := e.m.SignIn(email, pw); err == nil {
		t.Fatal("old email still signs in")
	}
	ok(e.m.SignIn("me@example.org", pw))
	if _, err := e.m.Recover("me@example.org", answers, ""); err == nil {
		t.Fatal("old answers still open Wrap C")
	}
	ok(e.m.Recover("me@example.org", [2]string{"blue   moon", "HILLTOP ROAD"}, ""))
	ok(e.m.Recover("me@example.org", [2]string{}, e.code)) // the printed code still works
}

// Wrong email codes add up over all links: 10 pause links and codes for a day, so new links can't
// buy endless guesses. A finished reset clears the count.
func TestWrongCodesAddUpOverLinks(t *testing.T) {
	e, _ := resetReady(t)
	r := ok(e.m.Recover(email, answers, ""))
	var l *Link
	wrong := func() string {
		if l.Code == "000000" {
			return "111111"
		}
		return "000000"
	}
	wrongs := 0
	for wrongs < MaxCodeWrong-1 {
		l = ok(r.NewLink())
		e.clk.add(LinkGap)
		for range 3 {
			if err := r.OpenCode(wrong()); !errors.As(err, new(*WrongCodeError)) {
				t.Fatalf("wrong code %d: %v", wrongs, err)
			}
			wrongs++
		}
	}
	// 9 so far; the 10th starts the pause
	var cp *CodesPausedError
	if err := r.OpenCode(wrong()); !errors.As(err, &cp) || !cp.Until.Equal(e.clk.now().Add(CodePause)) {
		t.Fatalf("10th wrong code: %v", err)
	}
	if err := r.OpenCode(l.Code); !errors.As(err, &cp) {
		t.Fatalf("code while paused: %v", err)
	}
	if _, err := r.NewLink(); !errors.As(err, &cp) {
		t.Fatalf("link while paused: %v", err)
	}
	// a new reset doesn't lift the pause
	r.Cancel()
	r = ok(e.m.Recover(email, answers, ""))
	if _, err := r.NewLink(); !errors.As(err, &cp) {
		t.Fatalf("link in a new reset: %v", err)
	}
	e.clk.add(CodePause)
	l = ok(r.NewLink())
	if err := r.OpenCode(l.Code); err != nil {
		t.Fatal(err)
	}
	if err := r.SetPassword("another long passphrase", "582941"); err != nil {
		t.Fatal(err)
	}
	if rec := ok(e.m.load()); rec.CodeWrong != 0 || rec.CodePauseUntil != 0 {
		t.Fatalf("count kept after the reset: %d %d", rec.CodeWrong, rec.CodePauseUntil)
	}
}
