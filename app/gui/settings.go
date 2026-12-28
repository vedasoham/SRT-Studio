//go:build desktop

package main

import (
	"encoding/json"
	"errors"
	"time"

	"srtstudio/internal/account"
	"srtstudio/internal/core"
	"srtstudio/internal/mail"
	"srtstudio/internal/prefs"
	"srtstudio/internal/store"
)

// Settings › Account & sign-in, PIN & lock, Appearance, Terminal and Connections. Every call here
// needs the open vault: nothing answers behind the lock.

func (a *App) unlocked() (*core.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sess == nil {
		return nil, errLocked
	}
	return a.sess, nil
}

var errLocked = errors.New("SRT Studio is locked. Enter your PIN.")

// AccountView is Settings › Account & sign-in and PIN & lock. No secrets.
type AccountView struct {
	User          string    `json:"user"`
	Email         string    `json:"email"`
	SignInDays    int       `json:"signInDays"`
	SignedInAt    int64     `json:"signedInAt"`
	SignedInUntil int64     `json:"signedInUntil"`
	PwChanged     int64     `json:"pwChanged"`
	PINSet        int64     `json:"pinSet"`
	PINDueAt      int64     `json:"pinDueAt"`
	WrongPIN      int       `json:"wrongPin"`
	CodeMade      int64     `json:"codeMade"`
	Questions     [2]string `json:"questions"`
	QuestionIDs   [2]int    `json:"questionIds"`
	Mail          *MailView `json:"mail"` // nil until set up
	LinksOpenApp  bool      `json:"linksOpenApp"`
	LastUnlock    int64     `json:"lastUnlock"`
}

// MailView is the mail account that sends reset links. Its password is never shown.
type MailView struct {
	mail.Config
	Tested int64 `json:"tested"`
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// Account reads the account for Settings.
func (a *App) Account() (AccountView, error) {
	s, err := a.unlocked()
	if err != nil {
		return AccountView{}, err
	}
	in, err := s.Acct.Info()
	if err != nil {
		return AccountView{}, err
	}
	v := AccountView{User: in.User, Email: in.Email, SignInDays: in.SignInDays, SignedInAt: ms(in.SignedInAt),
		SignedInUntil: ms(in.SignedInUntil), PwChanged: ms(in.PwChanged), PINSet: ms(in.PINSet),
		PINDueAt: ms(in.PINDueAt), WrongPIN: in.WrongPIN, CodeMade: ms(in.CodeMade), Questions: in.Questions,
		QuestionIDs: in.QuestionIDs, LinksOpenApp: linksOpenApp()}
	if in.MailSet {
		b, err := s.Acct.MailAccount()
		if err != nil {
			return v, err
		}
		mv := &MailView{Tested: ms(in.MailTested)}
		if json.Unmarshal(b, &mv.Config) == nil {
			v.Mail = mv
		}
	}
	if acts, err := s.DB.Logs(store.LogQuery{Source: "account", Limit: 60}); err == nil {
		for _, l := range acts {
			if l.Message == "Unlocked with PIN" || l.Message == "Signed in" {
				v.LastUnlock = l.TS
				break
			}
		}
	}
	return v, nil
}

// ActivityRow is one line of "Recent sign-ins on this computer" (requirement A8).
type ActivityRow struct {
	At    int64  `json:"at"`
	Level string `json:"level"` // info, warn, error
	Msg   string `json:"msg"`
}

// Activity lists recent sign-ins, PIN unlocks, locks and wrong attempts (the last 30 days).
func (a *App) Activity(limit int) ([]ActivityRow, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 40
	}
	rows, err := s.DB.Logs(store.LogQuery{Source: "account", Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]ActivityRow, 0, len(rows))
	for _, r := range rows {
		if r.Unreadable {
			out = append(out, ActivityRow{At: r.TS, Level: "warn", Msg: "A line that can't be read (changed outside the app)"})
			continue
		}
		out = append(out, ActivityRow{At: r.TS, Level: r.Level, Msg: r.Message})
	}
	return out, nil
}

// Result is the outcome of a Settings change: a message for a field, or nothing.
type Result struct {
	OK    bool    `json:"ok"`
	Field string  `json:"field,omitempty"`
	Msg   string  `json:"msg,omitempty"`
	Code  string  `json:"code,omitempty"` // a new recovery code to print
	Gate  *Screen `json:"gate,omitempty"` // the app locked (a password change): show this
}

func resultOf(err error, passwordField string) Result {
	if err == nil {
		return Result{OK: true}
	}
	var fe *account.FieldError
	var wp *account.WrongPasswordError
	var we *account.WaitError
	switch {
	case errors.As(err, &fe):
		return Result{Field: fe.Field, Msg: fe.Msg}
	case errors.As(err, &wp):
		msg := "That password isn't right. Check Caps Lock and try again."
		if !wp.WaitUntil.IsZero() {
			msg = wp.Error()
		}
		return Result{Field: passwordField, Msg: msg}
	case errors.As(err, &we):
		return Result{Field: passwordField, Msg: we.Error()}
	}
	return Result{Msg: err.Error()}
}

// SetSignInDays chooses how long a sign-in lasts: 3 or 4 days (from the next sign-in).
func (a *App) SetSignInDays(days int) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	err = s.Acct.SetSignInDays(s.Vault, days)
	if err == nil {
		s.Log.Info("account", "", "Sign-in now lasts "+map[int]string{3: "3", 4: "4"}[days]+" days")
	}
	return resultOf(err, "")
}

// ChangePassword changes the app password. The app then locks and asks for the new one.
func (a *App) ChangePassword(current, pw, again string) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	if pw != again {
		return Result{Field: "again", Msg: "The two passwords don't match."}
	}
	if err := s.Acct.ChangePassword(s.Vault, current, pw); err != nil {
		return resultOf(err, "current")
	}
	a.beforeLock()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lockLocked("password") // like every lock: remote displays close too
	scr := a.signInScreen("")
	scr.Note = "Password changed. Sign in with the new one: your sessions are still open behind the lock."
	return Result{OK: true, Gate: &scr}
}

// ChangeEmail changes the sign-in email (reset links go there).
func (a *App) ChangeEmail(password, email string) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	return resultOf(s.Acct.ChangeEmail(s.Vault, password, email), "password")
}

// ChangeQuestions replaces the 2 security questions and answers.
func (a *App) ChangeQuestions(password string, q1, q2 int, a1, a2 string) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	return resultOf(s.Acct.ChangeQuestions(s.Vault, password, [2]int{q1, q2}, [2]string{a1, a2}), "password")
}

// ChangePIN changes the PIN (the current one is checked and counted).
func (a *App) ChangePIN(current, pin, again string) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	if !sixDigits(current) {
		return Result{Field: "current", Msg: "Type your current PIN: 6 digits."}
	}
	if err := account.CheckPIN(pin); err != nil {
		return resultOf(err, "")
	}
	if pin != again {
		return Result{Field: "pin2", Msg: "The two PINs don't match. Type both again."}
	}
	err = s.Acct.ChangePIN(s.Vault, current, pin)
	var wp *account.WrongPINError
	switch {
	case errors.As(err, &wp):
		return Result{Field: "current", Msg: wp.Error()}
	case errors.Is(err, account.ErrSignInEnded):
		if a.isOpen() {
			a.beforeLock()
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.lockLocked("pins")
		scr := a.signInScreen(err.Error())
		return Result{Gate: &scr}
	}
	return resultOf(err, "current")
}

// NewRecoveryCode starts printing a new recovery code (the password is checked first).
func (a *App) NewRecoveryCode(password string) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	c, err := s.Acct.NewCode(s.Vault, password)
	if err != nil {
		return resultOf(err, "password")
	}
	a.mu.Lock()
	if a.sess == nil { // it locked meanwhile
		a.mu.Unlock()
		wipeKey(c)
		return Result{Msg: errLocked.Error()}
	}
	a.dropCodeChange()
	a.codeChange = c
	a.mu.Unlock()
	return Result{OK: true, Code: c.Code()}
}

// ConfirmRecoveryCode takes the new code's last 4 characters; then the old code stops working.
func (a *App) ConfirmRecoveryCode(last4 string) Result {
	if _, err := a.unlocked(); err != nil {
		return Result{Msg: err.Error()}
	}
	a.mu.Lock()
	c := a.codeChange
	a.codeChange = nil // this call has it now: a lock meanwhile doesn't wipe it while it is used
	a.mu.Unlock()
	if c == nil {
		return Result{Msg: "Start again: print a new code."}
	}
	if err := c.Confirm(last4); err != nil {
		a.mu.Lock()
		if a.sess != nil && a.codeChange == nil {
			a.codeChange = c // try the 4 characters again
		} else {
			wipeKey(c)
		}
		a.mu.Unlock()
		return Result{Field: "last4", Msg: err.Error()}
	}
	return Result{OK: true}
}

// Prefs reads the app settings.
func (a *App) Prefs() (prefs.Prefs, error) {
	if _, err := a.unlocked(); err != nil {
		return prefs.Prefs{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs, nil
}

// SavePrefs stores the app settings and returns them as stored (values put in range).
func (a *App) SavePrefs(p prefs.Prefs) (prefs.Prefs, error) {
	s, err := a.unlocked()
	if err != nil {
		return prefs.Prefs{}, err
	}
	a.mu.Lock()
	p.LastBackup = a.prefs.LastBackup // only a back-up sets it
	a.mu.Unlock()
	p, err = prefs.Save(s.Vault, p)
	if err != nil {
		return p, err
	}
	a.mu.Lock()
	old := a.prefs
	a.prefs = p
	a.mu.Unlock()
	if old.LockMinutes != p.LockMinutes || old.LockOnSleep != p.LockOnSleep {
		s.Log.Info("account", "", lockSetting(p))
	}
	return p, nil
}

func lockSetting(p prefs.Prefs) string {
	m := "Lock after " + map[int]string{5: "5", 10: "10", 15: "15", 30: "30"}[p.LockMinutes] + " minutes idle"
	if p.LockOnSleep {
		return m + ", and when the computer sleeps or the screen locks"
	}
	return m + "; not when the computer sleeps"
}

// SaveMail saves the mail account that sends reset links (the app password confirms it). An empty
// mailPassword keeps the saved one.
func (a *App) SaveMail(password string, cfg mail.Config, mailPassword string) Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	if err := cfg.Check(); err != nil {
		var fe *mail.FieldError
		if errors.As(err, &fe) {
			return Result{Field: "mail_" + fe.Field, Msg: fe.Msg}
		}
		return Result{Msg: err.Error()}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return Result{Msg: err.Error()}
	}
	return resultOf(s.Acct.SetMailAccount(s.Vault, password, b, mailPassword), "password")
}

// TestMail sends a test email to the account's address.
func (a *App) TestMail() Result {
	s, err := a.unlocked()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	in, err := s.Acct.Info()
	if err != nil {
		return Result{Msg: err.Error()}
	}
	if err := sendTestEmail(a.ctx, s.Acct, in.Email); err != nil {
		s.Log.Error("account", "", "The test email couldn't be sent: "+err.Error())
		return Result{Msg: err.Error() + " " + mailHint(err)}
	}
	if err := s.Acct.MarkMailTested(s.Vault); err != nil {
		return Result{Msg: err.Error()}
	}
	s.Log.Info("account", "", "Test email sent to "+maskEmail(in.Email))
	return Result{OK: true}
}

// RegisterLinks makes reset links (srtstudio://…) open this app.
func (a *App) RegisterLinks() Result {
	if _, err := a.unlocked(); err != nil {
		return Result{Msg: err.Error()}
	}
	if err := registerLinks(); err != nil {
		return Result{Msg: err.Error()}
	}
	return Result{OK: true}
}
