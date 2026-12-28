package account

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"srtstudio/internal/keyring"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock               { return &clock{time.Date(2026, 12, 17, 18, 42, 0, 0, time.UTC)} }
func opts(c *clock) Options          { return Options{Params: secure.Test, CodeParams: secure.Test, Now: c.now} }

// ok returns v, and fails the test (by panicking) when err isn't nil
func ok[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type env struct {
	t    *testing.T
	path string
	kr   *keyring.Memory
	clk  *clock
	db   *store.DB
	m    *Manager
	code string
}

const (
	email = "you@example.com"
	pw    = "correct horse battery"
	pin   = "246810"
)

var answers = [2]string{"Biscuit", "Porto"}

func newEnv(t *testing.T) *env {
	e := &env{t: t, path: filepath.Join(t.TempDir(), "rc.db"), kr: keyring.NewMemory(), clk: newClock()}
	e.reopen()
	return e
}

// reopen is a fresh start of the app on the same file and keyring.
func (e *env) reopen() {
	if e.db != nil {
		e.db.Close()
	}
	e.db = ok(store.Open(e.path))
	e.t.Cleanup(func() { e.db.Close() })
	e.m = New(e.db, e.kr, opts(e.clk))
}

func (e *env) signUp() *vault.Vault {
	e.code = secure.NewCode()
	v, err := e.m.SignUp(SignUp{User: "you", Email: "You@Example.com ", Password: pw, Questions: [2]int{0, 7},
		Answers: answers, Code: e.code, PIN: pin})
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *env) gate() Gate {
	e.t.Helper()
	e.reopen()
	return ok(e.m.Start())
}

func (e *env) unlock(p string) (*vault.Vault, error) {
	o, err := e.m.Unlock(p)
	if err != nil {
		return nil, err
	}
	return o.Vault()
}

type server struct{ Name, Password string }

func TestSignUpThenPINEveryStart(t *testing.T) {
	e := newEnv(t)
	if g := ok(e.m.Start()); g != GateSignUp {
		t.Fatalf("first start: %v", g)
	}
	v := e.signUp()
	id := ok(v.Put("server", "", server{"aws-prod", "s3cret"}))
	v.Close()

	if g := e.gate(); g != GatePIN {
		t.Fatalf("second start: %v", g)
	}
	v = ok(e.unlock(pin))
	got := ok(vault.Get[server](v, "server", id))
	if got.Value.Password != "s3cret" {
		t.Fatalf("got %+v", got)
	}
	in := ok(e.m.Info())
	if in.Email != "you@example.com" || in.Questions[1] != Questions[7] {
		t.Fatalf("info %+v", in)
	}
	// nothing secret or personal is readable in the file (or its write-ahead log)
	raw := ok(os.ReadFile(e.path))
	if wal, err := os.ReadFile(e.path + "-wal"); err == nil {
		raw = append(raw, wal...)
	}
	for _, s := range []string{pw, pin, "s3cret", "aws-prod", "biscuit", "Biscuit", e.code, "example.com",
		"Example.com", `"you"`} {
		if strings.Contains(string(raw), s) {
			t.Fatalf("%q is readable in the data file", s)
		}
	}
}

func TestSignUpRules(t *testing.T) {
	e := newEnv(t)
	base := SignUp{User: "you", Email: email, Password: pw, Questions: [2]int{0, 7}, Answers: answers,
		Code: secure.NewCode(), PIN: pin}
	cases := map[string]func(s *SignUp){
		"short password":  func(s *SignUp) { s.Password = "short" },
		"common password": func(s *SignUp) { s.Password = "Password2024!" },
		"password has id": func(s *SignUp) { s.Password = "you@example.com-xyz" },
		"same question":   func(s *SignUp) { s.Questions = [2]int{3, 3} },
		"short answer":    func(s *SignUp) { s.Answers[0] = " a " },
		"answer=password": func(s *SignUp) { s.Answers[1] = "Correct  Horse battery" },
		"simple PIN":      func(s *SignUp) { s.PIN = "135791" },
		"PIN not digits":  func(s *SignUp) { s.PIN = "12a456" },
		"bad email":       func(s *SignUp) { s.Email = "you@example" },
		"bad user":        func(s *SignUp) { s.User = "y u" },
		"code with U":     func(s *SignUp) { s.Code = "UUUU" },
	}
	for name, f := range cases {
		s := base
		f(&s)
		var fe *FieldError
		if _, err := e.m.SignUp(s); !errors.As(err, &fe) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if has, _ := e.db.HasAccount(); has {
		t.Fatal("a refused sign-up left an account")
	}
	if _, err := e.m.SignUp(base); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SignUp(base); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("second sign-up: %v", err)
	}
}

func TestFiveWrongPINsEndTheSignIn(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.gate()
	for left := 4; left >= 1; left-- {
		var we *WrongPINError
		if _, err := e.unlock("975310"); !errors.As(err, &we) || we.Left != left {
			t.Fatalf("want %d left: %v", left, err)
		}
	}
	// the right PIN resets the count
	ok(e.unlock(pin)).Close()
	for range 4 {
		e.unlock("975310")
	}
	if _, err := e.unlock("975310"); !errors.Is(err, ErrSignInEnded) {
		t.Fatalf("5th wrong PIN: %v", err)
	}
	if _, err := e.unlock(pin); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("right PIN after the sign-in ended: %v", err)
	}
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("gate %v", g)
	}
	if _, err := e.kr.Get(itemToken); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("token left in the keyring")
	}
	// password, then PIN
	p := ok(e.m.SignIn(email, pw))
	o := ok(p.PIN(pin))
	ok(o.Vault()).Close()
	if g := e.gate(); g != GatePIN {
		t.Fatalf("after sign-in: %v", g)
	}
}

func TestWrongPasswordsWaitDoubles(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.m.SignOut()
	e.gate()
	for i := 1; i <= 4; i++ {
		var we *WrongPasswordError
		if _, err := e.m.SignIn(email, "not the password"); !errors.As(err, &we) || !we.WaitUntil.IsZero() || we.Left != 5-i {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	var we *WrongPasswordError
	if _, err := e.m.SignIn("other@example.com", pw); !errors.As(err, &we) || we.WaitUntil.Sub(e.clk.t) != time.Minute {
		t.Fatalf("5th: %+v", err) // a wrong email counts too
	}
	var wait *WaitError
	if _, err := e.m.SignIn(email, pw); !errors.As(err, &wait) {
		t.Fatalf("during the wait: %v", err) // not even the right password is checked
	}
	e.clk.add(61 * time.Second)
	if _, err := e.m.SignIn(email, "still wrong"); !errors.As(err, &we) || we.WaitUntil.Sub(e.clk.t) != 2*time.Minute {
		t.Fatalf("6th: %v", err)
	}
	e.clk.add(121 * time.Second)
	p := ok(e.m.SignIn(" YOU@example.com", pw))
	ok(ok(p.PIN(pin)).Vault()).Close()
	if _, err := e.m.SignIn(email, "wrong again"); !errors.As(err, &we) || we.Left != 4 {
		t.Fatalf("count not reset: %v", err)
	}
}

func TestSignInLastsThreeDays(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.clk.add(71 * time.Hour)
	if g := e.gate(); g != GatePIN {
		t.Fatalf("day 3: %v", g)
	}
	e.clk.add(2 * time.Hour)
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("after 3 days: %v", g)
	}
	if _, err := e.unlock(pin); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("PIN after expiry: %v", err)
	}
}

func TestNewPINEvery30DaysNotTheLast3(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	cur := pin
	for i, next := range []string{"314159", "271828", "161803"} {
		e.clk.add(30*24*time.Hour + time.Minute)
		p := ok(e.m.SignIn(email, pw)) // the sign-in also ran out
		o := ok(p.PIN(cur))
		if !o.PINDue() {
			t.Fatalf("round %d: PIN not due", i)
		}
		if _, err := o.Vault(); !errors.Is(err, ErrPINDue) {
			t.Fatalf("vault opened before the new PIN: %v", err)
		}
		if err := o.SetNewPIN(cur); !errors.Is(err, ErrPINUsedBefore) {
			t.Fatalf("current PIN reused: %v", err)
		}
		if i > 0 {
			if err := o.SetNewPIN(pin); !errors.Is(err, ErrPINUsedBefore) {
				t.Fatalf("round %d: first PIN reused: %v", i, err)
			}
		}
		if err := o.SetNewPIN("123456"); err == nil {
			t.Fatal("simple PIN accepted")
		}
		if err := o.SetNewPIN(next); err != nil {
			t.Fatal(err)
		}
		ok(o.Vault()).Close()
		if g := e.gate(); g != GatePIN {
			t.Fatalf("round %d gate %v", i, g)
		}
		if _, err := e.unlock(cur); err == nil {
			t.Fatal("old PIN still works")
		}
		ok(e.unlock(next)).Close()
		cur = next
	}
	// three changes later the first PIN may come back
	e.clk.add(30*24*time.Hour + time.Minute)
	p := ok(e.m.SignIn(email, pw))
	o := ok(p.PIN(cur))
	if err := o.SetNewPIN(pin); err != nil {
		t.Fatalf("first PIN after 3 changes: %v", err)
	}
}

func TestPINDueAtStartKeepsSignIn(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	if err := e.m.SetSignInDays(ok(e.unlock(pin)), 4); err != nil {
		t.Fatal(err)
	}
	// sign in again close to day 30, so the PIN falls due inside a valid sign-in
	e.clk.add(29*24*time.Hour + 20*time.Hour)
	e.m.SignOut()
	p := ok(e.m.SignIn(email, pw))
	ok(ok(p.PIN(pin)).Vault()).Close()
	e.clk.add(5 * time.Hour)
	if g := e.gate(); g != GatePIN {
		t.Fatalf("gate %v", g)
	}
	o := ok(e.m.Unlock(pin))
	if !o.PINDue() {
		t.Fatal("PIN not due")
	}
	if err := o.SetNewPIN("314159"); err != nil {
		t.Fatal(err)
	}
	ok(o.Vault()).Close()
	ok(e.unlock("314159")).Close()
}

// The attack the user asked about: change the PIN or password "through the backend".
func TestOwnHashGetsNobodyIn(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	ok(v.Put("server", "", server{"aws-prod", "s3cret"}))
	v.Close()

	// 1. Edit the file with sqlite3: the seal breaks and the app refuses to open.
	var rec Record
	b := ok(e.db.Account())
	json.Unmarshal(b, &rec)
	evil := Secret{Salt: secure.Random(16), Params: secure.Test}
	evil.Check = checkOf("pin", evil.Params.Hash(secure.Pepper(make([]byte, 32), "pin", []byte("000000")), evil.Salt))
	rec.PIN = evil
	nb, _ := json.Marshal(rec)
	if _, err := e.db.SQL().Exec(`UPDATE account SET data = ? WHERE id = 1`, nb); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	if _, err := e.m.Start(); !errors.Is(err, store.ErrTampered) {
		t.Fatalf("edited file opened: %v", err)
	}

	// 2. Even someone who can also read the keyring and reseal the file gets nothing: the hash of
	//    their own PIN passes the check, but Wrap B was locked with the real PIN.
	e2 := newEnv(t)
	v = e2.signUp()
	ok(v.Put("server", "", server{"aws-prod", "s3cret"}))
	v.Close()
	e2.gate()
	ds := ok(e2.kr.Get(itemDevice))
	err := e2.m.update(func(r *Record) error {
		s := Secret{Salt: secure.Random(16), Params: secure.Test}
		s.Check = checkOf("pin", s.Params.Hash(secure.Pepper(ds, "pin", []byte("975310")), s.Salt))
		r.PIN = s
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := e2.unlock("975310"); err == nil || v != nil {
		t.Fatalf("own PIN hash opened the vault: %v", err)
	}
	if g := e2.gate(); g != GateSignIn {
		t.Fatalf("after the swapped hash: %v", g) // the sign-in ends; only the password opens it now
	}
}

func TestCopyOnAnotherComputer(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	other := filepath.Join(t.TempDir(), "rc.db")
	os.WriteFile(other, ok(os.ReadFile(e.path)), 0o600)
	db := ok(store.Open(other))
	defer db.Close()
	m := New(db, keyring.NewMemory(), opts(e.clk)) // a different keyring: no device secret
	if _, err := m.Start(); !errors.Is(err, ErrNoDeviceSecret) {
		t.Fatalf("copy opened: %v", err)
	}
}

func TestOlderCopyIsRefused(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	old := ok(os.ReadFile(e.path))
	e.gate()
	v := ok(e.unlock(pin))
	ok(v.Put("note", "", map[string]string{"text": "later"}))
	v.Close()
	e.db.Close()
	os.Remove(e.path + "-wal")
	os.Remove(e.path + "-shm")
	os.WriteFile(e.path, old, 0o600)
	e.db = nil
	e.reopen()
	if _, err := e.m.Start(); !errors.Is(err, store.ErrRolledBack) {
		t.Fatalf("older copy: %v", err)
	}
}

func TestResetWithAnswersKeepsTheVault(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	id := ok(v.Put("server", "", server{"aws-prod", "s3cret"}))
	if err := e.m.SetMailAccount(v, pw, []byte(`{"host":"mail.example.com"}`), "mail-pass"); err != nil {
		t.Fatal(err)
	}
	v.Close()
	e.m.SignOut()
	e.gate()

	if _, err := e.m.Recover("other@example.com", answers, ""); err == nil {
		t.Fatal("wrong email accepted")
	}
	for left := 2; left >= 0; left-- {
		var we *WrongRecoveryError
		if _, err := e.m.Recover(email, [2]string{"Rex", "Lisbon"}, ""); !errors.As(err, &we) || we.Left != left {
			t.Fatalf("want %d left: %v", left, err)
		}
	}
	var pe *PausedError
	if _, err := e.m.Recover(email, answers, ""); !errors.As(err, &pe) {
		t.Fatalf("not paused: %v", err)
	}
	if _, err := e.m.Recover(email, answers, secure.FormatCode(e.code)); !errors.As(err, &pe) {
		t.Fatalf("code not paused with the answers: %v", err)
	}
	e.clk.add(31 * time.Minute)
	r := ok(e.m.Recover(email, [2]string{"  biscuit ", "PORTO"}, ""))
	if err := r.SetPassword("a brand new passphrase", "582941"); !errors.Is(err, ErrLinkNeeded) {
		t.Fatalf("a reset without the email link: %v", err)
	}
	l := ok(r.NewLink())
	if err := r.OpenLink(l.Token); err != nil {
		t.Fatal(err)
	}
	if err := r.SetPassword("short", "582941"); err == nil {
		t.Fatal("weak new password accepted")
	}
	// the new PIN follows the PIN rules, and none of the last 3; a refused PIN doesn't end the reset
	for _, bad := range []string{"12345", "123456", "111111", pin} {
		var fe *FieldError
		if err := r.SetPassword("a brand new passphrase", bad); !errors.As(err, &fe) || fe.Field != "pin" {
			t.Fatalf("new PIN %q: %v", bad, err)
		}
	}
	if err := r.SetPassword("a brand new passphrase", "582941"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SignIn(email, pw); err == nil {
		t.Fatal("old password still works")
	}
	p := ok(e.m.SignIn(email, "a brand new passphrase"))
	var we2 *WrongPINError
	if _, err := p.PIN(pin); !errors.As(err, &we2) {
		t.Fatalf("the forgotten PIN still works: %v", err)
	}
	v = ok(ok(p.PIN("582941")).Vault()) // the new PIN opens it
	if got := ok(vault.Get[server](v, "server", id)); got.Value.Password != "s3cret" {
		t.Fatal("saved login lost in the reset")
	}
}

func TestRecoveryCode(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	defer v.Close()
	// typed the forgiving way
	typed := strings.ToLower(secure.FormatCode(e.code))
	r := ok(e.m.Recover(email, [2]string{}, strings.NewReplacer("0", "o", "1", "l").Replace(typed)))
	r.vk = nil

	var we *WrongRecoveryError
	if _, err := e.m.Recover(email, [2]string{}, secure.NewCode()); !errors.As(err, &we) || !we.Code || we.Left != 2 {
		t.Fatalf("wrong code: %v", err)
	}
	if _, err := e.m.Recover(email, [2]string{}, "7KQ4"); err == nil || errors.As(err, &we) {
		t.Fatalf("a short code must not cost a try: %v", err)
	}

	// a new code from Settings: password first, then the last 4 characters
	if _, err := e.m.NewCode(v, "wrong password"); err == nil {
		t.Fatal("new code without the password")
	}
	cc := ok(e.m.NewCode(v, pw))
	if _, err := e.m.Recover(email, [2]string{}, e.code); err != nil {
		t.Fatalf("old code must work until the new one is confirmed: %v", err)
	}
	if err := cc.Confirm("ZZZZ"); !errors.Is(err, ErrCodeMismatch) {
		t.Fatal(err)
	}
	c := cc.Code()
	if err := cc.Confirm(strings.ToLower(c[len(c)-4:])); err != nil {
		t.Fatal(err)
	}
	if err := cc.Confirm(c[len(c)-4:]); err == nil {
		t.Fatal("confirmed twice")
	}
	if _, err := e.m.Recover(email, [2]string{}, e.code); !errors.As(err, &we) {
		t.Fatalf("old code still works: %v", err)
	}
	ok(e.m.Recover(email, [2]string{}, c))
}

func TestChangePINAndSignOut(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	e.clk.add(MinPINAge)
	var we *WrongPINError
	if err := e.m.ChangePIN(v, "975310", "314159"); !errors.As(err, &we) {
		t.Fatalf("wrong current PIN: %v", err)
	}
	if err := e.m.ChangePIN(v, pin, "314159"); err != nil {
		t.Fatal(err)
	}
	v.Close()
	if g := e.gate(); g != GatePIN {
		t.Fatal(g)
	}
	ok(e.unlock("314159")).Close()
	if err := e.m.SignOut(); err != nil {
		t.Fatal(err)
	}
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("after sign-out: %v", g)
	}
}

func TestRules(t *testing.T) {
	for _, p := range []string{"111111", "123456", "654321", "135791", "024680", "901234", "121212", "123123", "112233"} {
		if !IsSimplePIN(p) {
			t.Errorf("%s should be simple", p)
		}
	}
	for _, p := range []string{"246810", "314159", "975310", "271828"} {
		if IsSimplePIN(p) {
			t.Errorf("%s should be fine", p)
		}
	}
	for _, p := range []string{"password", "P@ssw0rd", "Password2024!", "qwertyqwerty", "abcabcabcabc", "123456789012", "trustno1trustno1"} {
		if !IsCommonPassword(p) {
			t.Errorf("%s should be common", p)
		}
	}
	if IsCommonPassword(pw) {
		t.Error("a good passphrase was refused")
	}
	if NormAnswer("  Ｂｉｓｃｕｉｔ   Two ") != "biscuit two" {
		t.Errorf("norm %q", NormAnswer("  Ｂｉｓｃｕｉｔ   Two "))
	}
}

func TestAcceptCopyNeedsThePassword(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	old := ok(os.ReadFile(e.path))
	e.gate()
	ok(e.unlock(pin)).Close()
	e.m.SignOut() // a later change
	e.db.Close()
	os.Remove(e.path + "-wal")
	os.Remove(e.path + "-shm")
	os.WriteFile(e.path, old, 0o600)
	e.db = nil
	e.reopen()
	if _, err := e.m.Start(); !errors.Is(err, store.ErrRolledBack) {
		t.Fatal(err)
	}
	defer func(p time.Duration) { acceptCopyPause = p }(acceptCopyPause)
	acceptCopyPause = 10 * time.Millisecond
	start := time.Now()
	if err := e.m.AcceptCopy(email, "wrong password"); err == nil {
		t.Fatal("accepted without the password")
	}
	if time.Since(start) < acceptCopyPause {
		t.Fatal("no pause after a wrong password")
	}
	if err := e.m.AcceptCopy(email, pw); err != nil {
		t.Fatal(err)
	}
	// the older copy still holds Wrap B, but the sign-out removed the token from the keyring:
	// putting a file back can't bring an ended sign-in back
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("after accepting: %v", g)
	}
}

func TestCheckPINCountsLikeTheLock(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	defer v.Close()
	if err := e.m.CheckPIN(pin); err != nil {
		t.Fatal(err)
	}
	var we *WrongPINError
	for i := 0; i < MaxWrongPIN-1; i++ {
		if err := e.m.CheckPIN("975310"); !errors.As(err, &we) || we.Left != MaxWrongPIN-1-i {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if err := e.m.CheckPIN("975310"); !errors.Is(err, ErrSignInEnded) {
		t.Fatalf("the 5th wrong PIN: %v", err)
	}
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("after 5 wrong PINs: %v", g)
	}
}

// A PIN changed in Settings stays a day, so 3 quick changes can't bring the old one back.
func TestPINChangesNeedADay(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	var ts *PINTooSoonError
	if err := e.m.ChangePIN(v, pin, "314159"); !errors.As(err, &ts) || !ts.Until.Equal(e.clk.now().Add(MinPINAge)) {
		t.Fatalf("change right after sign-up: %v", err)
	}
	if in := ok(e.m.Info()); in.WrongPIN != 0 {
		t.Fatal("a refused change counted as a wrong PIN")
	}
	e.clk.add(MinPINAge)
	if err := e.m.ChangePIN(v, pin, "314159"); err != nil {
		t.Fatal(err)
	}
	e.clk.add(MinPINAge - time.Minute)
	if err := e.m.ChangePIN(v, "314159", "271828"); !errors.As(err, &ts) {
		t.Fatalf("second change within a day: %v", err)
	}
	e.clk.add(time.Minute)
	if err := e.m.ChangePIN(v, "314159", "271828"); err != nil {
		t.Fatal(err)
	}
	v.Close()
	// a due PIN can always be changed
	e.clk.add(PINLifetime)
	o := ok(ok(e.m.SignIn(email, pw)).PIN("271828"))
	if err := o.SetNewPIN("161803"); err != nil {
		t.Fatal(err)
	}
}

// Sign-up never replaces the device secret: a data file made with it (moved away, or in another
// data folder) still opens when put back.
func TestSignUpKeepsTheDeviceSecret(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	id := ok(v.Put("server", "", server{"aws-prod", "s3cret"}))
	v.Close()
	ds := ok(e.kr.Get(itemDevice))
	e.db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	e.db.Close()
	e.db = nil
	moved := e.path + ".moved"
	if err := os.Rename(e.path, moved); err != nil {
		t.Fatal(err)
	}
	os.Remove(e.path + "-wal")
	os.Remove(e.path + "-shm")

	if g := e.gate(); g != GateSignUp || !e.m.EarlierAccount() {
		t.Fatalf("empty folder: %v %v", g, e.m.EarlierAccount())
	}
	e.code = secure.NewCode()
	v2, err := e.m.SignUp(SignUp{User: "you", Email: email, Password: "another long passphrase",
		Questions: [2]int{1, 2}, Answers: answers, Code: e.code, PIN: "314159"})
	if err != nil {
		t.Fatal(err)
	}
	v2.Close()
	if got := ok(e.kr.Get(itemDevice)); string(got) != string(ds) {
		t.Fatal("sign-up replaced the device secret")
	}

	// put the first file back: it opens with its own password
	e.db.Close()
	e.db = nil
	os.Remove(e.path + "-wal")
	os.Remove(e.path + "-shm")
	if err := os.Rename(moved, e.path); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	if _, err := e.m.Start(); !errors.Is(err, store.ErrRolledBack) {
		t.Fatalf("first file back: %v", err)
	}
	defer func(p time.Duration) { acceptCopyPause = p }(acceptCopyPause)
	acceptCopyPause = 0
	if err := e.m.AcceptCopy(email, pw); err != nil {
		t.Fatal(err)
	}
	e.gate()
	if _, err := e.unlock(pin); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("the other sign-in's token opened Wrap B: %v", err)
	}
	v = ok(ok(ok(e.m.SignIn(email, pw)).PIN(pin)).Vault())
	if got := ok(vault.Get[server](v, "server", id)); got.Value.Password != "s3cret" {
		t.Fatal("saved login lost")
	}
	v.Close()

	if e.m.EarlierAccount() {
		t.Fatal("earlier account reported with an account")
	}

	// a device secret that can't be used is left alone too
	e2 := newEnv(t)
	if e2.m.EarlierAccount() {
		t.Fatal("earlier account on a new computer")
	}
	e2.kr.Set(itemDevice, []byte("short"))
	if _, err := e2.m.SignUp(SignUp{User: "you", Email: email, Password: pw, Questions: [2]int{0, 7},
		Answers: answers, Code: secure.NewCode(), PIN: pin}); err == nil || !strings.Contains(err.Error(), e2.path) {
		t.Fatalf("unusable secret: %v", err)
	}
	if got := ok(e2.kr.Get(itemDevice)); string(got) != "short" {
		t.Fatal("unusable secret replaced")
	}
}

// Tries made at the same time in another process (another Manager on the same file and keyring)
// are settled in the write lock: a right PIN typed against an older read can't outrun them.
func TestRightPINAfterOthersEndedTheSignIn(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.gate()
	rec := ok(e.m.load()) // this process read the record, then hashed the PIN for a while...
	odb := ok(store.Open(e.path))
	defer odb.Close()
	other := New(odb, e.kr, opts(e.clk))
	ok(other.Start())
	for range MaxWrongPIN {
		other.Unlock("975310")
	}
	// Wrap B is gone: right and wrong PINs get the same answer, and nothing is counted
	if _, err := e.m.checkPIN(rec, pin, true); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("right PIN after 5 wrong ones elsewhere: %v", err)
	}
	if _, err := e.m.checkPIN(rec, "975310", true); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("wrong PIN after the end: %v", err)
	}
	if in := ok(e.m.Info()); in.WrongPIN != 0 {
		t.Fatalf("wrong PINs %d counted after the end", in.WrongPIN)
	}
	if g := e.gate(); g != GateSignIn {
		t.Fatalf("gate %v", g)
	}

	// signed out elsewhere: not reported as too many wrong PINs
	ok(ok(ok(e.m.SignIn(email, pw)).PIN(pin)).Vault()).Close()
	rec = ok(e.m.load())
	ok(other.Start())
	if err := other.SignOut(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{pin, "975310"} {
		if _, err := e.m.checkPIN(rec, p, true); !errors.Is(err, ErrSignInNeeded) {
			t.Fatalf("PIN after a sign-out elsewhere: %v", err)
		}
	}
	if in := ok(e.m.Info()); in.WrongPIN != 0 {
		t.Fatalf("wrong PINs %d counted after the sign-out", in.WrongPIN)
	}

	// 4 wrong elsewhere, then a right one against the older read: the count is reset, not skipped
	ok(ok(ok(e.m.SignIn(email, pw)).PIN(pin)).Vault()).Close()
	rec = ok(e.m.load())
	for range MaxWrongPIN - 1 {
		other.Unlock("975310")
	}
	secure.Wipe(ok(e.m.checkPIN(rec, pin, true)))
	if in := ok(e.m.Info()); in.WrongPIN != 0 {
		t.Fatalf("wrong PINs %d after a right one", in.WrongPIN)
	}
	ok(e.unlock(pin)).Close()
}

// Once wrong tries elsewhere start the password wait or the reset pause, a guess checked against
// an older read gets the same answer whether it is right or wrong, and isn't counted.
func TestGuessesDuringOthersWaitLookTheSame(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	e.gate()
	odb := ok(store.Open(e.path))
	defer odb.Close()
	other := New(odb, e.kr, opts(e.clk))
	ok(other.Start())
	// hook runs once, after the record was read and before the guess is hashed
	var hook func()
	o := opts(e.clk)
	o.Now = func() time.Time {
		if f := hook; f != nil {
			hook = nil
			f()
		}
		return e.clk.now()
	}
	m := New(e.db, e.kr, o)
	ok(m.Start())
	wrongPw := func(n int) func() {
		return func() {
			for range n {
				other.SignIn(email, "wrong password!")
			}
		}
	}

	hook = wrongPw(FreeWrongPw)
	if _, err := m.SignIn(email, pw); !errors.As(err, new(*WaitError)) {
		t.Fatalf("right password as the wait starts: %v", err)
	}
	e.clk.add(time.Minute)
	hook = wrongPw(1)
	if _, err := m.SignIn(email, "wrong password!"); !errors.As(err, new(*WaitError)) {
		t.Fatalf("wrong password as the wait starts: %v", err)
	}
	if r := ok(e.m.load()); r.WrongPw != FreeWrongPw+1 {
		t.Fatalf("wrong passwords %d", r.WrongPw)
	}
	// Settings: the same, and a right password doesn't get past the wait
	e.clk.add(2 * time.Minute)
	for _, p := range []string{pw, "wrong password!"} {
		rec := ok(e.m.load())
		other.SignIn(email, "wrong password!")
		if _, err := m.checkPw(rec, p); !errors.As(err, new(*WaitError)) {
			t.Fatalf("Settings password during the wait: %v", err)
		}
		e.clk.add(time.Duration(ok(e.m.load()).PwWaitUntil-e.clk.now().UnixMilli()) * time.Millisecond)
	}
	if r := ok(e.m.load()); r.WrongPw != FreeWrongPw+3 {
		t.Fatalf("wrong passwords %d", r.WrongPw)
	}
	ok(ok(ok(m.SignIn(email, pw)).PIN(pin)).Vault()).Close()

	wrongAnswers := func() {
		for range MaxResetTries {
			other.Recover(email, [2]string{"no", "no"}, "")
		}
	}
	for _, a := range [][2]string{answers, {"no", "no"}} {
		hook = wrongAnswers
		if _, err := m.Recover(email, a, ""); !errors.As(err, new(*PausedError)) {
			t.Fatalf("answers %q as the pause starts: %v", a, err)
		}
		if r := ok(e.m.load()); r.ResetTries != 0 {
			t.Fatalf("reset tries %d", r.ResetTries)
		}
		e.clk.add(ResetPause)
	}
	ok(m.Recover(email, answers, "")).Cancel()
}

// The PIN change saves the PIN check and Wrap B together: without the sign-in token, neither changes.
func TestPINChangeIsOneWrite(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	defer v.Close()
	e.clk.add(MinPINAge)
	tok := ok(e.kr.Get(itemToken))
	e.kr.Delete(itemToken)
	if err := e.m.ChangePIN(v, pin, "314159"); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("change without the token: %v", err)
	}
	e.kr.Set(itemToken, tok)
	if err := e.m.CheckPIN(pin); err != nil {
		t.Fatalf("old PIN after a failed change: %v", err)
	}
	e.gate()
	ok(e.unlock(pin)).Close()
}

// An install whose PIN was hashed with older, cheaper settings moves to the new ones at the next
// right PIN, and keeps working.
func TestPINMovesToStrongerSettings(t *testing.T) {
	e := newEnv(t)
	e.signUp().Close()
	stronger := secure.Params{Time: 2, Memory: 64, Threads: 1}
	reopen := func() {
		e.reopen()
		o := opts(e.clk)
		o.PINParams = stronger
		e.m = New(e.db, e.kr, o)
		ok(e.m.Start())
	}
	reopen()
	if _, err := e.unlock("975310"); !errors.As(err, new(*WrongPINError)) {
		t.Fatalf("wrong PIN: %v", err)
	}
	ok(e.unlock(pin)).Close()
	rec := ok(e.m.load())
	if rec.PIN.Params != stronger || rec.PINHist[0].Params != stronger || len(rec.PINHist) != 1 {
		t.Fatalf("not moved: %+v %+v", rec.PIN.Params, rec.PINHist)
	}
	if rec.WrongPIN != 0 {
		t.Fatalf("wrong PINs %d", rec.WrongPIN)
	}
	reopen()
	ok(e.unlock(pin)).Close()
	// the "not the last 3" rule still knows the PIN
	e.clk.add(PINLifetime)
	o := ok(ok(e.m.SignIn(email, pw)).PIN(pin))
	if err := o.SetNewPIN(pin); !errors.Is(err, ErrPINUsedBefore) {
		t.Fatalf("current PIN reused: %v", err)
	}

	// the sign-in moves it too
	e2 := newEnv(t)
	e2.signUp().Close()
	e2.m.SignOut()
	o2 := opts(e2.clk)
	o2.PINParams = stronger
	e2.reopen()
	e2.m = New(e2.db, e2.kr, o2)
	ok(e2.m.Start())
	ok(ok(ok(e2.m.SignIn(email, pw)).PIN(pin)).Vault()).Close()
	if rec := ok(e2.m.load()); rec.PIN.Params != stronger {
		t.Fatal("sign-in didn't move the PIN")
	}
	e2.reopen()
	e2.m = New(e2.db, e2.kr, o2)
	ok(e2.m.Start())
	ok(e2.unlock(pin)).Close()
}

// A new recovery code needs the password, and wrong ones count as at sign-in.
func TestNewCodeCountsWrongPasswords(t *testing.T) {
	e := newEnv(t)
	v := e.signUp()
	defer v.Close()
	for range FreeWrongPw - 1 {
		if _, err := e.m.NewCode(v, "wrong password!"); !errors.As(err, new(*WrongPasswordError)) {
			t.Fatalf("wrong password: %v", err)
		}
	}
	var wp *WrongPasswordError
	if _, err := e.m.NewCode(v, "wrong password!"); !errors.As(err, &wp) || wp.WaitUntil.IsZero() {
		t.Fatalf("5th wrong password: %v", err)
	}
	if _, err := e.m.NewCode(v, pw); !errors.As(err, new(*WaitError)) {
		t.Fatalf("during the wait: %v", err)
	}
	e.clk.add(2 * time.Minute)
	ok(e.m.NewCode(v, pw))
}
