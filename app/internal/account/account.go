// Package account is the way into SRT Studio: sign-up, sign-in every 3 or 4 days, the PIN at
// every start, a new PIN every 30 days, and the recovery wraps.
//
// The vault key is random and is never stored as is. Each way in holds its own locked copy (a wrap):
//
//	A  password + device secret                 at sign-in
//	B  PIN + sign-in token + device secret      at each start; deleted after 5 wrong PINs or sign-out
//	C  the 2 answers + device secret            only in a reset
//	D  the printed recovery code + device secret only in a reset (the code itself is never stored)
//
// The password, the PIN (and the last 3) and the answers are kept only as salted Argon2id results,
// peppered with the device secret from the OS keyring. Changing a stored hash opens no wrap, so it
// gets nobody in; the seal (package store) makes the app refuse a file that was changed at all.
package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"srtstudio/internal/keyring"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

// Keyring item names.
const (
	itemDevice = "device-secret"
	itemSeal   = "seal"
	itemToken  = "signin-token"
)

// Limits from the requirements (Table 3).
const (
	MaxWrongPIN      = 5
	FreeWrongPw      = 5 // wrong passwords before the wait starts
	MaxResetTries    = 3
	ResetPause       = 30 * time.Minute
	PINLifetime      = 30 * 24 * time.Hour
	PINHistory       = 3
	MinPINAge        = 24 * time.Hour // between two PIN changes in Settings, unless the PIN is due
	DefaultSignInDay = 3
	maxPwWait        = 24 * time.Hour
)

// Errors worded for the person using the app.
var (
	ErrAccountExists  = errors.New("An account already exists on this computer.")
	ErrNoDeviceSecret = errors.New("This computer's keyring no longer has SRT Studio's device secret, so the vault can't be opened. The data file was not changed.")
	ErrSignInNeeded   = errors.New("Sign in with your email and password.")
	ErrSignInEnded    = errors.New("Too many wrong PINs. Sign in with your password to continue.")
	ErrPINDue         = errors.New("Your PIN is 30 days old. Choose a new one to continue.")
	ErrCodeMismatch   = errors.New("That isn't how the code ends. Check the last 4 characters.")
	ErrPINChanged     = errors.New("The PIN was just changed in another window. Type the new PIN.")
)

// PINTooSoonError: the PIN was changed in Settings less than a day ago.
type PINTooSoonError struct{ Until time.Time }

func (e *PINTooSoonError) Error() string {
	return "You changed your PIN less than a day ago. You can change it again after " +
		e.Until.Format("Mon 15:04") + "."
}

// WrongPasswordError: the email and password don't match.
type WrongPasswordError struct {
	Left      int       // tries before the wait starts
	WaitUntil time.Time // set once the wait has started
}

func (e *WrongPasswordError) Error() string {
	if !e.WaitUntil.IsZero() {
		return "Too many wrong passwords. " + waitText(e.WaitUntil)
	}
	return "That email and password don't match. Check Caps Lock and try again."
}

// WaitError: passwords are not checked until Until.
type WaitError struct{ Until time.Time }

func (e *WaitError) Error() string { return "Too many wrong passwords. " + waitText(e.Until) }

func waitText(until time.Time) string {
	d := time.Until(until).Round(time.Minute)
	if d <= time.Minute {
		return "Try again in a minute."
	}
	if d < time.Hour {
		return fmt.Sprintf("Try again in %d minutes.", int(d.Minutes()))
	}
	return "Try again at " + until.Format("15:04") + "."
}

// WrongPINError: a wrong PIN, with the tries left.
type WrongPINError struct{ Left int }

func (e *WrongPINError) Error() string {
	return fmt.Sprintf("Wrong PIN. %s, then you must sign in with your password.", tries(e.Left))
}

func tries(n int) string {
	if n == 1 {
		return "1 try left"
	}
	return fmt.Sprintf("%d tries left", n)
}

// WrongRecoveryError: wrong answers or a wrong recovery code; the tries are shared.
type WrongRecoveryError struct {
	Left int
	Code bool
}

func (e *WrongRecoveryError) Error() string {
	what := "One or both answers are wrong."
	if e.Code {
		what = "That isn't your newest recovery code."
	}
	if e.Left == 0 {
		return what + " No tries left. For your safety, answers and recovery codes are paused for 30 minutes."
	}
	return fmt.Sprintf("%s %s.", what, tries(e.Left))
}

// PausedError: answers and codes are paused after 3 wrong tries.
type PausedError struct{ Until time.Time }

func (e *PausedError) Error() string {
	return "Answers and recovery codes are paused for your safety. " + waitText(e.Until)
}

// Secret is how a typed secret is kept: a salt, the Argon2id settings and a check value.
type Secret struct {
	Salt   []byte        `json:"salt"`
	Params secure.Params `json:"params"`
	Check  []byte        `json:"check,omitempty"`
}

// Wrap is one locked copy of the vault key.
type Wrap struct {
	Nonce []byte `json:"n"`
	Box   []byte `json:"b"`
}

// Record is the account record. It is sealed with the rest of the data file.
type Record struct {
	V          int    `json:"v"`
	ID         string `json:"id"`
	User       string `json:"-"`   // in Who
	Email      string `json:"-"`   // in Who
	Who        Wrap   `json:"who"` // name and email, encrypted with a key from the device secret
	Created    int64  `json:"created"`
	SignInDays int    `json:"signin_days"`

	Password    Secret `json:"password"`
	PwChanged   int64  `json:"pw_changed"`
	WrongPw     int    `json:"wrong_pw"`
	PwWaitUntil int64  `json:"pw_wait_until"`

	PIN      Secret   `json:"pin"`
	PINSet   int64    `json:"pin_set"`
	PINHist  []Secret `json:"pin_hist"` // the last 3 PINs, newest (the current one) first
	WrongPIN int      `json:"wrong_pin"`

	SignedInAt    int64 `json:"signed_in_at"`
	SignedInUntil int64 `json:"signed_in_until"`

	Questions       [2]int `json:"questions"`
	Answers         Secret `json:"answers"` // no check value: Wrap C is the check
	Code            Secret `json:"code"`    // no check value: Wrap D is the check; the code isn't stored
	CodeMade        int64  `json:"code_made"`
	ResetTries      int    `json:"reset_tries"`
	ResetPauseUntil int64  `json:"reset_pause_until"`

	Wraps map[string]Wrap `json:"wraps"`
	KCV   []byte          `json:"kcv"` // proves that a wrap gave the right vault key

	// Password reset by email (reset.go)
	Mail       *Wrap      `json:"mail,omitempty"`        // the mail account that sends reset links, encrypted like Who
	MailTested int64      `json:"mail_tested,omitempty"` // when a test email last went out
	Link       *resetLink `json:"link,omitempty"`        // the newest reset link, until it is used, replaced or spent

	CodeWrong      int   `json:"code_wrong,omitempty"`       // wrong email codes over all links since the last reset
	CodePauseUntil int64 `json:"code_pause_until,omitempty"` // no links or email codes until then
}

// Options tune a Manager. The zero value is the app's normal set-up.
type Options struct {
	Params     secure.Params // Argon2id for the password and answers; default secure.Strong
	PINParams  secure.Params // for the PIN (and so Wrap B); default secure.PIN, or Params when that is set
	CodeParams secure.Params // for the recovery code; default secure.Light
	Now        func() time.Time
	OnEvent    func(level, msg string) // account events, for the log (no secrets in them)
}

// Manager guards the way in.
type Manager struct {
	db  *store.DB
	kr  keyring.Keyring
	opt Options
	ds  []byte // device secret, once loaded
}

// New makes a Manager for a data file and a keyring.
func New(db *store.DB, kr keyring.Keyring, opt Options) *Manager {
	if opt.PINParams == (secure.Params{}) {
		opt.PINParams = secure.PIN
		if opt.Params != (secure.Params{}) {
			opt.PINParams = opt.Params // tests set Params alone, to stay fast
		}
	}
	if opt.Params == (secure.Params{}) {
		opt.Params = secure.Strong
	}
	if opt.CodeParams == (secure.Params{}) {
		opt.CodeParams = secure.Light
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Manager{db: db, kr: kr, opt: opt}
}

func (m *Manager) now() time.Time { return m.opt.Now() }

func (m *Manager) event(level, msg string) {
	if m.opt.OnEvent != nil {
		m.opt.OnEvent(level, msg)
	}
}

// Gate is the step the person must pass next.
type Gate int

const (
	GateSignUp Gate = iota // first start: make the account
	GateSignIn             // the password is due (every 3-4 days, after sign-out or 5 wrong PINs)
	GatePIN                // every start
)

func (g Gate) String() string { return [...]string{"sign-up", "sign-in", "PIN"}[g] }

type sealer struct {
	kr  keyring.Keyring
	key []byte
}

func (s *sealer) SealKey() []byte { return s.key }

func (s *sealer) LoadSeal() (store.SealState, error) {
	var st store.SealState
	b, err := s.kr.Get(itemSeal)
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(b, &st)
}

func (s *sealer) SaveSeal(st store.SealState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.kr.Set(itemSeal, b)
}

func (m *Manager) useDeviceSecret(ds []byte) {
	m.ds = ds
	m.db.SetSealer(&sealer{kr: m.kr, key: secure.Derive(ds, nil, "rc/seal/v1")})
	rk := secure.Derive(ds, nil, "rc/records/v1")
	m.db.SetRecordKey(rk)
	secure.Wipe(rk)
}

// Start loads the device secret, checks the whole data file, and says which gate is next.
// A file changed outside the app gives store.ErrTampered or store.ErrRolledBack.
func (m *Manager) Start() (Gate, error) {
	has, err := m.db.HasAccount()
	if err != nil {
		return 0, err
	}
	if !has {
		return GateSignUp, nil
	}
	if m.ds == nil {
		ds, err := m.kr.Get(itemDevice)
		if errors.Is(err, keyring.ErrNotFound) {
			return 0, ErrNoDeviceSecret
		}
		if err != nil {
			return 0, fmt.Errorf("the OS keyring can't be read: %w", err)
		}
		if len(ds) != secure.KeySize {
			return 0, store.ErrTampered
		}
		m.useDeviceSecret(ds)
	}
	if err := m.db.Verify(); err != nil {
		if errors.Is(err, store.ErrTampered) || errors.Is(err, store.ErrRolledBack) {
			m.event("error", "The data file check failed: "+err.Error())
		}
		return 0, err
	}
	rec, err := m.load()
	if err != nil {
		return 0, err
	}
	if !m.signedIn(rec) {
		if _, hasB := rec.Wraps["B"]; hasB || rec.SignedInUntil != 0 {
			_ = m.endSignIn("") // the sign-in ran out: drop Wrap B and the token
		}
		return GateSignIn, nil
	}
	return GatePIN, nil
}

func (m *Manager) signedIn(rec *Record) bool {
	if rec.SignedInUntil <= m.now().UnixMilli() {
		return false
	}
	if _, ok := rec.Wraps["B"]; !ok {
		return false
	}
	_, err := m.kr.Get(itemToken)
	return err == nil
}

type who struct {
	User  string `json:"u"`
	Email string `json:"e"`
}

func whoAAD(id string) []byte { return []byte("rc-who-v1\x00" + id) }

// encode puts the name and email in Who, encrypted, and turns the record into bytes for the data file,
// so the file shows no name or email; the seal stops anyone changing them.
func (m *Manager) encode(rec *Record) ([]byte, error) {
	if m.ds == nil {
		return nil, ErrNoDeviceSecret
	}
	plain, err := json.Marshal(who{User: rec.User, Email: rec.Email})
	if err != nil {
		return nil, err
	}
	k := secure.Derive(m.ds, nil, "rc/account/who/v1")
	defer secure.Wipe(k, plain)
	rec.Who.Nonce, rec.Who.Box = secure.Seal(k, plain, whoAAD(rec.ID))
	return json.Marshal(rec)
}

// decode reads the record from the data file and opens the name and email.
func (m *Manager) decode(b []byte) (*Record, error) {
	if m.ds == nil {
		return nil, ErrNoDeviceSecret
	}
	rec := &Record{}
	if err := json.Unmarshal(b, rec); err != nil || rec.V != 1 {
		return nil, store.ErrTampered
	}
	k := secure.Derive(m.ds, nil, "rc/account/who/v1")
	defer secure.Wipe(k)
	plain, err := secure.Open(k, rec.Who.Nonce, rec.Who.Box, whoAAD(rec.ID))
	if err != nil {
		return nil, store.ErrTampered
	}
	defer secure.Wipe(plain)
	var w who
	if err := json.Unmarshal(plain, &w); err != nil {
		return nil, store.ErrTampered
	}
	rec.User, rec.Email = w.User, w.Email
	return rec, nil
}

func (m *Manager) load() (*Record, error) {
	b, err := m.db.Account()
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errors.New("no account yet: sign up first")
	}
	return m.decode(b)
}

// errKeep, returned by an update's fn, ends it without writing anything.
var errKeep = errors.New("account: no change")

// update reads the record inside the write lock, changes it and seals it again.
func (m *Manager) update(fn func(rec *Record) error) error {
	err := m.db.Write(func(w *store.Writer) error {
		b, err := w.Account()
		if err != nil {
			return err
		}
		rec, err := m.decode(b)
		if err != nil {
			return err
		}
		if err := fn(rec); err != nil {
			return err
		}
		nb, err := m.encode(rec)
		if err != nil {
			return err
		}
		w.PutAccount(nb)
		return nil
	})
	if errors.Is(err, errKeep) {
		return nil
	}
	return err
}

// ---- derivations ----

func (m *Manager) master(label string, s Secret, typed []byte) []byte {
	p := secure.Pepper(m.ds, label, typed)
	defer secure.Wipe(p)
	return s.Params.Hash(p, s.Salt)
}

func checkOf(label string, master []byte) []byte {
	return secure.Derive(master, nil, "rc/"+label+"/check")
}

func kekOf(label string, master, extra []byte) []byte {
	return secure.Derive(master, extra, "rc/"+label+"/wrap")
}

func newSecret(p secure.Params) Secret { return Secret{Salt: secure.Random(16), Params: p} }

func wrapAAD(rec *Record, name string) []byte {
	return []byte("rc-wrap-v1\x00" + name + "\x00" + rec.ID)
}

func kcv(rec *Record, vk []byte) []byte { return secure.MAC(vk, []byte("rc-kcv-v1"), []byte(rec.ID)) }

func setWrap(rec *Record, name string, kek, vk []byte) {
	n, b := secure.Seal(kek, vk, wrapAAD(rec, name))
	if rec.Wraps == nil {
		rec.Wraps = map[string]Wrap{}
	}
	rec.Wraps[name] = Wrap{Nonce: n, Box: b}
}

var errNoWrap = errors.New("account: wrap missing")

func openWrap(rec *Record, name string, kek []byte) ([]byte, error) {
	w, ok := rec.Wraps[name]
	if !ok {
		return nil, errNoWrap
	}
	vk, err := secure.Open(kek, w.Nonce, w.Box, wrapAAD(rec, name))
	if err != nil {
		return nil, err
	}
	if !secure.Equal(kcv(rec, vk), rec.KCV) {
		secure.Wipe(vk)
		return nil, store.ErrTampered
	}
	return vk, nil
}

func answersInput(a [2]string) []byte { return []byte(NormAnswer(a[0]) + "\x00" + NormAnswer(a[1])) }

// ---- sign-up ----

// SignUp is everything the sign-up steps collect.
type SignUp struct {
	User       string
	Email      string
	Password   string
	Questions  [2]int
	Answers    [2]string
	Code       string // the code that was shown to be printed (secure.NewCode)
	PIN        string
	SignInDays int // 3 or 4; 0 means 3
}

// Check validates the sign-up fields and returns the first problem.
func (s *SignUp) Check() error {
	if err := CheckUser(s.User); err != nil {
		return err
	}
	if err := CheckEmail(s.Email); err != nil {
		return err
	}
	if err := CheckPassword(s.Password, s.User, s.Email); err != nil {
		return err
	}
	if err := CheckQuestions(s.Questions); err != nil {
		return err
	}
	for i, a := range s.Answers {
		if err := CheckAnswer([]string{"a1", "a2"}[i], a, s.Password); err != nil {
			return err
		}
	}
	if _, err := secure.NormalizeCode(s.Code); err != nil {
		return fieldErr("code", err.Error())
	}
	if err := CheckPIN(s.PIN); err != nil {
		return err
	}
	if s.SignInDays != 0 && s.SignInDays != 3 && s.SignInDays != 4 {
		return fieldErr("signin_days", "Choose 3 or 4 days.")
	}
	return nil
}

// SignUp makes the account and opens the vault. It only works on a computer with no account.
func (m *Manager) SignUp(s SignUp) (*vault.Vault, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	if has, err := m.db.HasAccount(); err != nil || has {
		if err == nil {
			err = ErrAccountExists
		}
		return nil, err
	}
	code, _ := secure.NormalizeCode(s.Code)
	days := s.SignInDays
	if days == 0 {
		days = DefaultSignInDay
	}
	// A device secret already in the keyring belongs to an earlier account, whose data file isn't
	// where this one is. It is kept, never replaced: without it that file could never open again.
	ds, err := m.kr.Get(itemDevice)
	kept := err == nil
	switch {
	case err == nil && len(ds) != secure.KeySize:
		return nil, fmt.Errorf("This computer's keyring holds a SRT Studio device secret that can't be used, so no account was made, to keep it as it is. The data file was expected at %s.", m.db.Path())
	case errors.Is(err, keyring.ErrNotFound):
		ds = secure.Random(secure.KeySize)
		if err := m.kr.Set(itemDevice, ds); err != nil {
			return nil, fmt.Errorf("the OS keyring can't be written: %w", err)
		}
	case err != nil:
		return nil, fmt.Errorf("the OS keyring can't be read: %w", err)
	}
	m.useDeviceSecret(ds)

	now := m.now()
	vk := secure.Random(secure.KeySize)
	defer secure.Wipe(vk)
	rec := &Record{V: 1, ID: vault.NewID(), User: strings.TrimSpace(s.User), Email: NormEmail(s.Email),
		Created: now.UnixMilli(), SignInDays: days}
	rec.KCV = kcv(rec, vk)

	// A: password
	rec.Password = newSecret(m.opt.Params)
	mp := m.master("password", rec.Password, []byte(s.Password))
	rec.Password.Check = checkOf("password", mp)
	setWrap(rec, "A", kekOf("password", mp, nil), vk)
	rec.PwChanged = now.UnixMilli()

	// B: PIN + sign-in token
	rec.PIN = newSecret(m.opt.PINParams)
	mpin := m.master("pin", rec.PIN, []byte(s.PIN))
	rec.PIN.Check = checkOf("pin", mpin)
	rec.PINHist = []Secret{rec.PIN}
	rec.PINSet = now.UnixMilli()
	tok := secure.Random(secure.KeySize)
	if err := m.kr.Set(itemToken, tok); err != nil {
		return nil, fmt.Errorf("the OS keyring can't be written: %w", err)
	}
	setWrap(rec, "B", kekOf("pin", mpin, tok), vk)
	rec.SignedInAt = now.UnixMilli()
	rec.SignedInUntil = now.Add(time.Duration(days) * 24 * time.Hour).UnixMilli()

	// C: the 2 answers
	rec.Questions = s.Questions
	rec.Answers = newSecret(m.opt.Params)
	ma := m.master("answers", rec.Answers, answersInput(s.Answers))
	setWrap(rec, "C", kekOf("answers", ma, nil), vk)

	// D: the printed code
	rec.Code = newSecret(m.opt.CodeParams)
	mc := m.master("code", rec.Code, []byte(code))
	setWrap(rec, "D", kekOf("code", mc, nil), vk)
	rec.CodeMade = now.UnixMilli()
	secure.Wipe(mp, mpin, ma, mc, tok)

	b, err := m.encode(rec)
	if err != nil {
		return nil, err
	}
	if err := m.db.Write(func(w *store.Writer) error { w.PutAccount(b); return nil }); err != nil {
		return nil, err
	}
	if kept {
		m.event("warn", "A device secret from an earlier account was kept, so that account's data file still opens: "+
			"put it back at "+m.db.Path()+" (move this one aside first) and accept it with its password.")
	}
	m.event("info", "Account made for "+rec.Email+"; signed in")
	return vault.New(m.db, vk), nil
}

// EarlierAccount says that an account was made on this computer before (its device secret is in
// the keyring) while the data file has none: that account's file isn't at the data file's path.
// The sign-up page can say so before a new account is made.
func (m *Manager) EarlierAccount() bool {
	if has, err := m.db.HasAccount(); err != nil || has {
		return false
	}
	_, err := m.kr.Get(itemDevice)
	return err == nil
}

// ---- sign-in and PIN ----

// PendingSignIn is a checked password: the PIN comes next.
type PendingSignIn struct {
	m  *Manager
	vk []byte
}

// SignIn checks the email and password. 5 wrong tries start a wait that doubles each time.
func (m *Manager) SignIn(email, password string) (*PendingSignIn, error) {
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	now := m.now()
	if rec.PwWaitUntil > now.UnixMilli() {
		return nil, &WaitError{time.UnixMilli(rec.PwWaitUntil)}
	}
	mp := m.master("password", rec.Password, []byte(password))
	defer secure.Wipe(mp)
	if NormEmail(email) != rec.Email || !secure.Equal(checkOf("password", mp), rec.Password.Check) {
		werr, err := m.countWrongPw(now)
		if err != nil {
			return nil, err
		}
		m.event("warn", "Wrong password at sign-in")
		return nil, werr
	}
	vk, err := openWrap(rec, "A", kekOf("password", mp, nil))
	if err != nil {
		return nil, store.ErrTampered // the password is right, so the wrap must have been changed
	}
	err = m.update(func(r *Record) error {
		if r.PwWaitUntil > now.UnixMilli() { // wrong tries made meanwhile, in another process
			return &WaitError{time.UnixMilli(r.PwWaitUntil)}
		}
		r.WrongPw, r.PwWaitUntil = 0, 0
		return nil
	})
	if err != nil {
		secure.Wipe(vk)
		return nil, err
	}
	return &PendingSignIn{m: m, vk: vk}, nil
}

// checkPIN compares a PIN with the stored check. A wrong PIN is counted; the 5th ends the sign-in.
// The outcome is settled inside the write lock, so tries made at the same time in other processes
// can't get past the count. With unlock set, the PIN only counts while Wrap B is there, and the
// Wrap B in force is put in rec.
func (m *Manager) checkPIN(rec *Record, pin string, unlock bool) ([]byte, error) {
	mpin := m.master("pin", rec.PIN, []byte(pin))
	right := secure.Equal(checkOf("pin", mpin), rec.PIN.Check)
	var left int
	ended, gone := false, false
	err := m.update(func(r *Record) error {
		b, hasB := r.Wraps["B"]
		switch {
		case r.WrongPIN >= MaxWrongPIN:
			ended = true // other tries ended the sign-in meanwhile
			return errKeep
		case unlock && !hasB:
			gone = true // ended meanwhile, in another process: signed out, ran out or wrong PINs
			return errKeep
		case !secure.Equal(r.PIN.Check, rec.PIN.Check):
			return ErrPINChanged
		case right:
			if unlock {
				rec.Wraps["B"] = b
			}
			if r.WrongPIN == 0 {
				return errKeep
			}
			r.WrongPIN = 0
			return nil
		}
		r.WrongPIN++
		left = MaxWrongPIN - r.WrongPIN
		return nil
	})
	if err != nil || ended || gone || !right {
		secure.Wipe(mpin)
	}
	switch {
	case err != nil:
		return nil, err
	case gone:
		return nil, ErrSignInNeeded // Wrap B is gone already, so there's nothing to end
	case ended:
		if err := m.endSignIn(""); err != nil {
			return nil, err
		}
		return nil, ErrSignInEnded
	case right:
		return mpin, nil
	}
	if left <= 0 {
		if err := m.endSignIn("Sign-in ended after 5 wrong PINs"); err != nil {
			return nil, err
		}
		return nil, ErrSignInEnded
	}
	m.event("warn", "Wrong PIN")
	return nil, &WrongPINError{Left: left}
}

// endSignIn deletes Wrap B and the sign-in token: only the password opens the vault again.
func (m *Manager) endSignIn(why string) error {
	err := m.update(func(r *Record) error {
		delete(r.Wraps, "B")
		r.SignedInUntil, r.WrongPIN = 0, 0
		return nil
	})
	if err != nil {
		return err
	}
	if err := m.kr.Delete(itemToken); err != nil {
		return err
	}
	if why != "" {
		m.event("warn", why)
	}
	return nil
}

// PIN finishes a sign-in. If the PIN is due, the vault opens only after a new PIN is set.
func (p *PendingSignIn) PIN(pin string) (*Opened, error) {
	m := p.m
	if p.vk == nil {
		return nil, ErrSignInNeeded
	}
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	mpin, err := m.checkPIN(rec, pin, false)
	if err != nil {
		if errors.Is(err, ErrSignInEnded) {
			secure.Wipe(p.vk)
			p.vk = nil
		}
		return nil, err
	}
	defer secure.Wipe(mpin)
	o := &Opened{m: m, vk: p.vk, signIn: true}
	p.vk = nil // the Opened owns the key now
	if m.pinDue(rec) {
		o.due = true
		return o, nil
	}
	if err := o.makeWrapB(mpin, true); err != nil {
		return nil, err
	}
	if rec.PIN.Params != m.opt.PINParams {
		m.upgradePIN(pin, o.vk)
	}
	m.event("info", "Signed in")
	return o, nil
}

func (m *Manager) pinDue(rec *Record) bool {
	return m.now().Sub(time.UnixMilli(rec.PINSet)) >= PINLifetime
}

// Unlock is the PIN at start, while the sign-in is valid.
func (m *Manager) Unlock(pin string) (*Opened, error) {
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	if !m.signedIn(rec) {
		return nil, ErrSignInNeeded
	}
	mpin, err := m.checkPIN(rec, pin, true)
	if err != nil {
		return nil, err
	}
	defer secure.Wipe(mpin)
	tok, err := m.kr.Get(itemToken)
	if err != nil {
		return nil, ErrSignInNeeded
	}
	defer secure.Wipe(tok)
	vk, err := openWrap(rec, "B", kekOf("pin", mpin, tok))
	if err != nil {
		if errors.Is(err, store.ErrTampered) {
			return nil, err
		}
		// the token in the keyring doesn't fit Wrap B: ask for the password rather than guess
		_ = m.endSignIn("The sign-in token didn't match; the password is needed")
		return nil, ErrSignInNeeded
	}
	o := &Opened{m: m, vk: vk, due: m.pinDue(rec)}
	if !o.due && rec.PIN.Params != m.opt.PINParams {
		m.upgradePIN(pin, vk)
	}
	m.event("info", "Unlocked with PIN")
	return o, nil
}

// upgradePIN hashes the PIN again with today's settings (Options.PINParams) when it was set with
// older ones, and makes Wrap B again under it. It runs after a right PIN, so installs made before
// the settings were raised move over at their next start. A failure is only logged: the old PIN
// hash and Wrap B stay, and it is tried again next time.
func (m *Manager) upgradePIN(pin string, vk []byte) {
	rec, err := m.load()
	if err != nil {
		return
	}
	old := rec.PIN
	b, hasB := rec.Wraps["B"]
	mold := m.master("pin", old, []byte(pin))
	same := secure.Equal(checkOf("pin", mold), old.Check)
	secure.Wipe(mold)
	if !same || !hasB || old.Params == m.opt.PINParams {
		return // changed meanwhile
	}
	tok, err := m.kr.Get(itemToken)
	if err != nil {
		return
	}
	defer secure.Wipe(tok)
	s := newSecret(m.opt.PINParams)
	mpin := m.master("pin", s, []byte(pin))
	defer secure.Wipe(mpin)
	s.Check = checkOf("pin", mpin)
	err = m.update(func(r *Record) error {
		if !secure.Equal(r.PIN.Check, old.Check) || !secure.Equal(r.Wraps["B"].Nonce, b.Nonce) {
			return errKeep // changed meanwhile
		}
		for i, h := range r.PINHist {
			if secure.Equal(h.Check, old.Check) {
				r.PINHist[i] = s // the same PIN, so the "not the last 3" rule still knows it
			}
		}
		r.PIN = s
		setWrap(r, "B", kekOf("pin", mpin, tok), vk)
		return nil
	})
	if err != nil {
		m.event("warn", "The PIN couldn't be moved to stronger settings; this is tried again at the next start")
		return
	}
	m.event("info", "PIN moved to stronger settings")
}

// Opened holds the vault key after the PIN. Vault() gives the vault, unless a new PIN is due.
type Opened struct {
	m      *Manager
	vk     []byte
	due    bool
	signIn bool
}

// PINDue says that SetNewPIN must be called before the vault opens.
func (o *Opened) PINDue() bool { return o.due }

// Vault opens the vault. It fails with ErrPINDue while a new PIN is due.
// It can be called once; the key is then held only by the vault.
func (o *Opened) Vault() (*vault.Vault, error) {
	if o.due {
		return nil, ErrPINDue
	}
	if o.vk == nil {
		return nil, vault.ErrClosed
	}
	v := vault.New(o.m.db, o.vk)
	secure.Wipe(o.vk)
	o.vk = nil
	return v, nil
}

// makeWrapB locks the vault key under the PIN and a sign-in token. A sign-in makes a new token and
// a new end date; a PIN change at start keeps the token.
func (o *Opened) makeWrapB(mpin []byte, newToken bool) error {
	tok, err := o.m.signInToken(newToken)
	if err != nil {
		return err
	}
	defer secure.Wipe(tok)
	now := o.m.now()
	return o.m.update(func(r *Record) error { o.putWrapB(r, mpin, tok, newToken, now); return nil })
}

// signInToken makes and keeps a new sign-in token, or reads the one there is.
func (m *Manager) signInToken(newToken bool) ([]byte, error) {
	if !newToken {
		tok, err := m.kr.Get(itemToken)
		if err != nil {
			return nil, ErrSignInNeeded
		}
		return tok, nil
	}
	tok := secure.Random(secure.KeySize)
	if err := m.kr.Set(itemToken, tok); err != nil {
		return nil, fmt.Errorf("the OS keyring can't be written: %w", err)
	}
	return tok, nil
}

func (o *Opened) putWrapB(r *Record, mpin, tok []byte, newToken bool, now time.Time) {
	setWrap(r, "B", kekOf("pin", mpin, tok), o.vk)
	if newToken {
		r.SignedInAt = now.UnixMilli()
		r.SignedInUntil = now.Add(time.Duration(r.SignInDays) * 24 * time.Hour).UnixMilli()
	}
}

// setPIN stores a new PIN: its check, the history of the last 3, and a new Wrap B.
func (m *Manager) setPIN(o *Opened, newPIN string, newToken bool) error {
	if err := CheckPIN(newPIN); err != nil {
		return err
	}
	rec, err := m.load()
	if err != nil {
		return err
	}
	for _, h := range rec.PINHist {
		mh := m.master("pin", h, []byte(newPIN))
		same := secure.Equal(checkOf("pin", mh), h.Check)
		secure.Wipe(mh)
		if same {
			return ErrPINUsedBefore
		}
	}
	s := newSecret(m.opt.PINParams)
	mpin := m.master("pin", s, []byte(newPIN))
	defer secure.Wipe(mpin)
	s.Check = checkOf("pin", mpin)
	tok, err := m.signInToken(newToken)
	if err != nil {
		return err
	}
	defer secure.Wipe(tok)
	now := m.now()
	// one write: the PIN check and Wrap B never disagree, even after a crash
	if err := m.update(func(r *Record) error {
		r.PIN = s
		r.PINHist = append([]Secret{s}, r.PINHist...)
		if len(r.PINHist) > PINHistory {
			r.PINHist = r.PINHist[:PINHistory]
		}
		r.PINSet = now.UnixMilli()
		r.WrongPIN = 0
		o.putWrapB(r, mpin, tok, newToken, now)
		return nil
	}); err != nil {
		return err
	}
	m.event("info", "New PIN set")
	return nil
}

// SetNewPIN sets the new PIN that is due (every 30 days), then the vault can open.
func (o *Opened) SetNewPIN(newPIN string) error {
	if !o.due {
		return errors.New("no new PIN is due")
	}
	if err := o.m.setPIN(o, newPIN, o.signIn); err != nil {
		return err
	}
	o.due = false
	if o.signIn {
		o.m.event("info", "Signed in")
	}
	return nil
}

// ChangePIN changes the PIN of an open vault (Settings). The current PIN is checked and counted.
// Unless the PIN is due, it can't be changed again within a day (MinPINAge), so a few quick changes
// can't bring back an old PIN past the "not one of the last 3" rule.
func (m *Manager) ChangePIN(v *vault.Vault, current, newPIN string) error {
	rec, err := m.load()
	if err != nil {
		return err
	}
	now, set := m.now(), time.UnixMilli(rec.PINSet)
	if !m.pinDue(rec) && !now.Before(set) && now.Before(set.Add(MinPINAge)) {
		return &PINTooSoonError{Until: set.Add(MinPINAge)}
	}
	mpin, err := m.checkPIN(rec, current, false)
	if err != nil {
		return err
	}
	secure.Wipe(mpin)
	vk, err := v.Key()
	if err != nil {
		return err
	}
	defer secure.Wipe(vk)
	return m.setPIN(&Opened{m: m, vk: vk}, newPIN, false)
}

// CheckPIN asks for the PIN again while the vault is open (to show a saved password). Wrong PINs
// count as at the lock screen: the 5th ends the sign-in (ErrSignInEnded).
func (m *Manager) CheckPIN(pin string) error {
	rec, err := m.load()
	if err != nil {
		return err
	}
	mpin, err := m.checkPIN(rec, pin, false)
	if err != nil {
		return err
	}
	secure.Wipe(mpin)
	return nil
}

// SignOut ends the sign-in: the password is needed at the next start.
func (m *Manager) SignOut() error {
	if err := m.endSignIn(""); err != nil {
		return err
	}
	m.event("info", "Signed out")
	return nil
}

// ---- the printed recovery code ----

// CodeChange is a new recovery code waiting to be confirmed. Until then the old code works.
type CodeChange struct {
	m    *Manager
	vk   []byte
	code string
}

// NewCode starts printing a new recovery code (Settings › Account). The password is checked first.
func (m *Manager) NewCode(v *vault.Vault, password string) (*CodeChange, error) {
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	mp, err := m.checkPw(rec, password) // counted, with the wait, as at sign-in
	if err != nil {
		return nil, err
	}
	secure.Wipe(mp)
	vk, err := v.Key()
	if err != nil {
		return nil, err
	}
	return &CodeChange{m: m, vk: vk, code: secure.NewCode()}, nil
}

// Code is the new code, in groups of 4, to show and print.
func (c *CodeChange) Code() string { return secure.FormatCode(c.code) }

// Confirm takes the last 4 characters as proof the code was kept, then replaces Wrap D.
func (c *CodeChange) Confirm(last4 string) error {
	if c.vk == nil {
		return errors.New("this code change is finished")
	}
	l := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(last4, "-", "")))
	l = strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(l)
	if l != c.code[len(c.code)-4:] {
		return ErrCodeMismatch
	}
	m := c.m
	s := newSecret(m.opt.CodeParams)
	mc := m.master("code", s, []byte(c.code))
	defer func() { secure.Wipe(mc, c.vk); c.vk = nil }()
	now := m.now()
	err := m.update(func(r *Record) error {
		r.Code = s
		setWrap(r, "D", kekOf("code", mc, nil), c.vk)
		r.CodeMade = now.UnixMilli()
		return nil
	})
	if err == nil {
		m.event("info", "New recovery code made; the old one no longer works")
	}
	return err
}

// ---- recovery: the 2 answers or the printed code, then the email link (reset.go) ----

// Recovery is an opened Wrap C or D. Once the email link (or its 6-digit code) is given, a new
// password can be set, keeping the vault.
type Recovery struct {
	m      *Manager
	vk     []byte
	linked bool // the link or its code was accepted
	links  int  // links sent in this reset
}

// Recover opens the vault key with the 2 answers or, when code isn't empty, the printed code.
// Answers and codes share 3 tries; then both pause for 30 minutes.
func (m *Manager) Recover(email string, answers [2]string, code string) (*Recovery, error) {
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	now := m.now()
	if NormEmail(email) != rec.Email {
		return nil, fieldErr("email", "No account with that email on this computer.")
	}
	if rec.ResetPauseUntil > now.UnixMilli() {
		return nil, &PausedError{time.UnixMilli(rec.ResetPauseUntil)}
	}
	var vk []byte
	useCode := code != ""
	if useCode {
		c, err := secure.NormalizeCode(code)
		if err != nil {
			return nil, fieldErr("code", err.Error()) // a typing slip isn't a try
		}
		mc := m.master("code", rec.Code, []byte(c))
		vk, err = openWrap(rec, "D", kekOf("code", mc, nil))
		secure.Wipe(mc)
		if errors.Is(err, store.ErrTampered) {
			return nil, err
		}
	} else {
		ma := m.master("answers", rec.Answers, answersInput(answers))
		vk, err = openWrap(rec, "C", kekOf("answers", ma, nil))
		secure.Wipe(ma)
		if errors.Is(err, store.ErrTampered) {
			return nil, err
		}
	}
	if vk == nil {
		var werr *WrongRecoveryError
		err := m.update(func(r *Record) error {
			if r.ResetPauseUntil > now.UnixMilli() { // paused meanwhile: answer as for a right try
				return &PausedError{time.UnixMilli(r.ResetPauseUntil)}
			}
			r.ResetTries++
			werr = &WrongRecoveryError{Left: max(0, MaxResetTries-r.ResetTries), Code: useCode}
			if r.ResetTries >= MaxResetTries {
				r.ResetTries = 0
				r.ResetPauseUntil = now.Add(ResetPause).UnixMilli()
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		m.event("warn", "Wrong "+map[bool]string{true: "recovery code", false: "answers"}[useCode]+" in a password reset")
		return nil, werr
	}
	err = m.update(func(r *Record) error {
		if r.ResetPauseUntil > now.UnixMilli() { // wrong tries made meanwhile, in another process
			return &PausedError{time.UnixMilli(r.ResetPauseUntil)}
		}
		r.ResetTries, r.ResetPauseUntil = 0, 0
		return nil
	})
	if err != nil {
		secure.Wipe(vk)
		return nil, err
	}
	return &Recovery{m: m, vk: vk}, nil
}

// SetPassword locks the vault key under a new password (a new Wrap A) and sets a new PIN, so a
// forgotten PIN is replaced too. It needs the email link or its code first (OpenLink, OpenCode),
// and uses the link up. The PIN follows the usual rules and can't be one of the last 3. Saved
// logins and notes stay; the sign-in ends, so the next start asks for the new password, then the
// new PIN.
func (r *Recovery) SetPassword(newPassword, newPIN string) error {
	m := r.m
	if r.vk == nil {
		return ErrResetFinished
	}
	if !r.linked {
		return ErrLinkNeeded
	}
	rec, err := m.load()
	if err != nil {
		return err
	}
	if err := CheckPassword(newPassword, rec.User, rec.Email); err != nil {
		return err
	}
	if err := CheckPIN(newPIN); err != nil {
		return err
	}
	for _, h := range rec.PINHist {
		mh := m.master("pin", h, []byte(newPIN))
		same := secure.Equal(checkOf("pin", mh), h.Check)
		secure.Wipe(mh)
		if same {
			return ErrPINUsedBefore
		}
	}
	s := newSecret(m.opt.Params)
	mp := m.master("password", s, []byte(newPassword))
	defer func() { secure.Wipe(mp); r.Cancel() }()
	s.Check = checkOf("password", mp)
	ps := newSecret(m.opt.PINParams)
	mpin := m.master("pin", ps, []byte(newPIN))
	ps.Check = checkOf("pin", mpin)
	secure.Wipe(mpin) // Wrap B is made at the next sign-in, from the PIN typed then
	now := m.now()
	if err := m.update(func(x *Record) error {
		x.Password = s
		setWrap(x, "A", kekOf("password", mp, nil), r.vk)
		x.PwChanged = now.UnixMilli()
		x.WrongPw, x.PwWaitUntil = 0, 0
		x.PIN = ps
		x.PINHist = append([]Secret{ps}, x.PINHist...)
		if len(x.PINHist) > PINHistory {
			x.PINHist = x.PINHist[:PINHistory]
		}
		x.PINSet = now.UnixMilli()
		x.WrongPIN = 0
		x.Link = nil // a link works once
		x.CodeWrong, x.CodePauseUntil = 0, 0
		return nil
	}); err != nil {
		return err
	}
	if err := m.endSignIn(""); err != nil {
		return err
	}
	m.event("info", "Password and PIN reset by email; saved logins and notes kept")
	return nil
}

// Cancel forgets the opened vault key: the reset stops here.
func (r *Recovery) Cancel() {
	secure.Wipe(r.vk)
	r.vk = nil
	r.linked = false
}

// acceptCopyPause follows a wrong password in AcceptCopy.
var acceptCopyPause = 2 * time.Second

// AcceptCopy is for a data file whose seal is intact but which isn't the copy this computer last
// saved (store.ErrRolledBack): after a crash, a power cut or a back-up you put back yourself. The
// email and password are checked; then the keyring is told to trust the file as it is.
func (m *Manager) AcceptCopy(email, password string) error {
	if m.ds == nil {
		if _, err := m.Start(); err != nil && !errors.Is(err, store.ErrRolledBack) {
			return err
		}
	}
	b, err := m.db.AccountMACOnly()
	if err != nil {
		return err
	}
	rec, err := m.decode(b)
	if err != nil {
		return err
	}
	mp := m.master("password", rec.Password, []byte(password))
	defer secure.Wipe(mp)
	if NormEmail(email) != rec.Email || !secure.Equal(checkOf("password", mp), rec.Password.Check) {
		// A file the keyring doesn't trust can't be written, so the try can't be counted: a
		// pause after each wrong one slows guessing instead.
		time.Sleep(acceptCopyPause)
		return &WrongPasswordError{Left: -1}
	}
	vk, err := openWrap(rec, "A", kekOf("password", mp, nil))
	if err != nil {
		return store.ErrTampered
	}
	secure.Wipe(vk)
	if err := m.db.AcceptCurrent(); err != nil {
		return err
	}
	m.event("warn", "An older or different copy of the data file was accepted with the password")
	return nil
}

// ---- for display ----

// Info is what Settings and `srt status` show. It holds no secrets.
type Info struct {
	User          string
	Email         string
	SignInDays    int
	SignedInAt    time.Time // zero when signed out
	SignedInUntil time.Time
	PwChanged     time.Time
	PINSet        time.Time
	PINDueAt      time.Time
	WrongPIN      int // since the last right PIN
	CodeMade      time.Time
	Questions     [2]string
	QuestionIDs   [2]int
	MailSet       bool      // a mail account for reset links is set up
	MailTested    time.Time // zero until a test email went out
}

// Info reads the account record.
func (m *Manager) Info() (Info, error) {
	rec, err := m.load()
	if err != nil {
		return Info{}, err
	}
	in := Info{User: rec.User, Email: rec.Email, SignInDays: rec.SignInDays,
		PwChanged: time.UnixMilli(rec.PwChanged), PINSet: time.UnixMilli(rec.PINSet),
		PINDueAt: time.UnixMilli(rec.PINSet).Add(PINLifetime), WrongPIN: rec.WrongPIN,
		CodeMade: time.UnixMilli(rec.CodeMade), QuestionIDs: rec.Questions, MailSet: rec.Mail != nil}
	if CheckQuestions(rec.Questions) == nil {
		in.Questions = [2]string{Questions[rec.Questions[0]], Questions[rec.Questions[1]]}
	}
	if rec.SignedInUntil > 0 {
		in.SignedInUntil = time.UnixMilli(rec.SignedInUntil)
		in.SignedInAt = time.UnixMilli(rec.SignedInAt)
	}
	if rec.MailTested > 0 {
		in.MailTested = time.UnixMilli(rec.MailTested)
	}
	return in, nil
}

// SetSignInDays chooses how often the password is asked: every 3 or 4 days.
func (m *Manager) SetSignInDays(v *vault.Vault, days int) error {
	if days != 3 && days != 4 {
		return fieldErr("signin_days", "Choose 3 or 4 days.")
	}
	if _, err := v.Key(); err != nil {
		return err
	}
	return m.update(func(r *Record) error { r.SignInDays = days; return nil })
}

// Close forgets the device secret.
func (m *Manager) Close() { secure.Wipe(m.ds) }

// Cancel wipes the vault key a sign-in still holds, when it is dropped before its PIN.
func (p *PendingSignIn) Cancel() { secure.Wipe(p.vk); p.vk = nil }

// Close wipes the vault key when the vault was never opened from it (Vault already did).
func (o *Opened) Close() { secure.Wipe(o.vk); o.vk = nil }

// Cancel wipes the vault key a recovery code change holds, when it isn't confirmed.
func (c *CodeChange) Cancel() { secure.Wipe(c.vk); c.vk = nil }
