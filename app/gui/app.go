//go:build desktop

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"srtstudio/internal/account"
	"srtstudio/internal/core"
	"srtstudio/internal/prefs"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/usage"
	"srtstudio/internal/xfer"
)

// App is what the window's script can call. Nothing past the gates answers until the PIN (and, when
// due, the password) has been given: the vault stays shut until then.
type App struct {
	ctx     context.Context
	started time.Time
	timed   bool // the start time has been written (SRT_TIMING)

	mu      sync.Mutex
	core    *core.App
	pending *account.PendingSignIn // password accepted; the PIN comes next
	opened  *account.Opened        // PIN accepted, but a new PIN is due first
	sess    *core.Session          // nil while locked
	prefs   prefs.Prefs            // read from the vault at unlock

	signupCode string              // the recovery code shown during sign-up, until the account exists
	recovery   *account.Recovery   // a password reset in progress (answers or code given)
	linkToken  string              // a reset link that arrived before its answers were given
	codeChange *account.CodeChange // a new recovery code being printed in Settings
	startLink  string              // a reset link the app was started with

	lastTouch time.Time // the last key or mouse move the window reported
	stopLive  context.CancelFunc

	readyMu sync.Mutex    // not a.mu: the window saves its notes while a lock waits
	ready   chan struct{} // closed by LockReady while a lock waits for the window

	terms *terms
	pool  *core.Pool   // one connection per server, shared by tabs, Files and transfers
	eng   *xfer.Engine // the transfer queue
	files filesState
	tests testState
	fwd   forwards  // port forwards
	disp  displays  // remote displays open now
	edits editState // server files open in an editor here
}

func newApp() *App {
	a := &App{terms: newTerms(), started: time.Now(), prefs: prefs.Defaults()}
	a.terms.app = a
	a.edits.a = a
	a.pool = &core.Pool{Linger: a.linger, OnClose: a.terms.connClosed}
	a.eng = newEngine(a)
	a.pool.OnOpen = func(c *core.Conn) {
		a.terms.openedConn(c) // a VPN it started is stopped after its last connection, when Settings say so
		a.eng.Kick(c.Server.ID)
		a.fwd.connOpened(c.Server.ID)
		a.edits.kick(c.Server.ID)
		a.emit("conn:open", c.Server.ID)
	}
	return a
}

// linger is how long a connection nothing uses stays open (Settings › Connections). A VPN the app
// started and should stop after its last session doesn't wait for it.
func (a *App) linger(c *core.Conn) time.Duration {
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	if p.StopVPN && c.VPN != "" && c.VPNStarted {
		return 0
	}
	if p.KeepOpen < 0 {
		return -1
	}
	return time.Duration(p.KeepOpen) * lingerUnit
}

// lingerUnit is a "minute" of Settings › Connections › Keep open. The smoke test's build shortens it.
var lingerUnit = time.Minute

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.terms.ctx = ctx
	go a.idleWatch(ctx)
	go watchLock(ctx, func(why string) { a.lockFor(why) })
	if smokeStart != nil {
		smokeStart(a, ctx) // the smoke test's hook: only in builds with the smoketest tag
	}
}

// Set only by smokehook.go, which is built only with the smoketest tag (tools/gui-smoke.sh); the app
// itself never has it.
var smokeStart func(*App, context.Context)

// idleUnit is what a "minute" of the idle lock is. The smoke test's build shortens it.
var idleUnit = time.Minute

func (a *App) shutdown(context.Context) {
	a.closeDisplays("the app quit")
	a.fwd.stopAll()
	a.edits.stopAll()
	a.terms.closeAll(usage.Quit)
	a.eng.CancelAll(3 * time.Second)
	a.filesClose()
	a.closeTests()
	a.terms.waitClosed(2 * time.Second)
	a.pool.CloseAll()
	a.pool.Wait(2 * time.Second) // a VPN the app started may need stopping
	a.terms.waitStops(3 * time.Second)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.forgetReset()
	a.dropKeys()
	if a.sess != nil {
		a.endLive()
		a.sess.Lock()
		a.sess = nil
	}
	if a.core != nil {
		a.core.Close()
	}
}

// secondStart is another start of the app (a reset link was opened, or the launcher was used again):
// bring this window forward and take its link.
func (a *App) secondStart(link string) {
	if a.ctx != nil {
		runtime.WindowUnminimise(a.ctx)
		runtime.WindowShow(a.ctx)
	}
	if link != "" {
		a.openLink(link)
	}
}

func (a *App) emit(name string, data ...interface{}) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, name, data...)
	}
}

// Screen tells the window what to show.
type Screen struct {
	// signup, signin, pin, newpin, forgot, forgot-sent, reset, reset-verify, reset-done, reset-expired, open, error
	Name      string       `json:"name"`
	Msg       string       `json:"msg,omitempty"`
	Field     string       `json:"field,omitempty"` // the field Msg is about
	Hint      string       `json:"hint,omitempty"`
	Note      string       `json:"note,omitempty"` // a calm notice above the form (why this gate)
	User      string       `json:"user,omitempty"`
	Email     string       `json:"email,omitempty"` // masked on the reset pages
	Questions []string     `json:"questions,omitempty"`
	Expires   int64        `json:"expires,omitempty"`  // Unix ms: when the reset link stops working
	ResendAt  int64        `json:"resendAt,omitempty"` // Unix ms: when another link can be sent
	Days      int          `json:"days,omitempty"`     // how long a sign-in lasts
	MailSet   bool         `json:"mailSet,omitempty"`
	FirstRun  bool         `json:"firstRun,omitempty"` // the account was just made
	Prefs     *prefs.Prefs `json:"prefs,omitempty"`
}

func errScreen(app *core.App, err error) Screen {
	switch {
	case errors.Is(err, store.ErrTampered):
		return Screen{Name: "error", Msg: "SRT Studio won't open: the data file was changed outside the app.",
			Hint: "Nothing was opened or changed. If you didn't edit " + app.DB.Path() + ", someone else may have."}
	case errors.Is(err, store.ErrRolledBack):
		return Screen{Name: "error", Msg: "SRT Studio won't open: the data file is an older or different copy than the one it last saved.",
			Hint: "After a crash or a back-up you put back yourself, accept it in a terminal with: srt check -accept"}
	case errors.Is(err, account.ErrNoDeviceSecret):
		return Screen{Name: "error", Msg: err.Error(),
			Hint: "On a new computer, an encrypted back-up will bring your data over (milestone 6)."}
	}
	return Screen{Name: "error", Msg: "Something went wrong: " + err.Error()}
}

// fieldScreen shows a rule's message at its field.
func fieldScreen(name string, err error) Screen {
	var fe *account.FieldError
	if errors.As(err, &fe) {
		return Screen{Name: name, Msg: fe.Msg, Field: fe.Field}
	}
	return Screen{Name: name, Msg: err.Error()}
}

// Start opens the data file and says which gate is next. The page calls it once it has loaded.
func (a *App) Start() Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if os.Getenv("SRT_TIMING") != "" && !a.timed {
		a.timed = true // the first call only: the page calls Start again after a reset
		fmt.Fprintf(os.Stderr, "timing: window ready %d ms after start\n", time.Since(a.started).Milliseconds())
	}
	if a.sess != nil {
		return a.openScreen(false)
	}
	if a.core == nil {
		c, err := core.Open()
		if err != nil {
			return Screen{Name: "error", Msg: "The data file can't be opened.", Hint: err.Error()}
		}
		a.core = c
		c.Log.OnAdd = a.logAdded
	}
	scr := a.gate()
	if tok := a.startLink; tok != "" && scr.Name != "signup" && scr.Name != "error" {
		a.startLink = ""
		return a.linkScreen(tok)
	}
	return scr
}

func (a *App) gate() Screen {
	a.dropGates()
	g, err := a.core.Acct.Start()
	if err != nil {
		return errScreen(a.core, err)
	}
	switch g {
	case account.GateSignUp:
		scr := Screen{Name: "signup"}
		if a.core.Acct.EarlierAccount() {
			// its data file is gone or was moved: say so, in case it was a mistake
			scr.Note = "An account was made on this computer before, but its data isn't at " + a.core.DB.Path() +
				". If you moved it, close SRT Studio and put it back; otherwise make a new account."
		}
		return scr
	case account.GateSignIn:
		return a.signInScreen("")
	}
	return Screen{Name: "pin"}
}

func (a *App) signInScreen(msg string) Screen {
	s := Screen{Name: "signin", Msg: msg, Days: account.DefaultSignInDay}
	if in, err := a.core.Acct.Info(); err == nil {
		s.Days = in.SignInDays
		if !in.PwChanged.IsZero() && in.SignedInAt.IsZero() && msg == "" {
			s.Note = fmt.Sprintf("Your sign-in ended. It lasts %d days, and also ends when you sign out or change your password.", in.SignInDays)
		}
	}
	return s
}

// ---- sign-up ----

// Questions lists the 8 security questions.
func (a *App) Questions() []string { return account.Questions[:] }

// PasswordCheck is what the password rules say while it is typed.
type PasswordCheck struct {
	Long      bool   `json:"long"`      // at least 12 characters
	NotID     bool   `json:"notId"`     // not the email or username
	NotCommon bool   `json:"notCommon"` // not a common password
	Strength  int    `json:"strength"`  // 0-4
	Msg       string `json:"msg"`       // the first rule it breaks
}

// CheckPassword applies the password rules as it is typed (sign-up, reset, change).
func (a *App) CheckPassword(pw, user, email string) PasswordCheck {
	c := PasswordCheck{Long: len([]rune(pw)) >= 12, NotCommon: pw != "" && !account.IsCommonPassword(pw)}
	err := account.CheckPassword(pw, user, email)
	var fe *account.FieldError
	c.NotID = pw != "" && !(errors.As(err, &fe) && strings.Contains(fe.Msg, "email or username"))
	if err != nil {
		c.Msg = err.Error()
	}
	if err == nil {
		n := len([]rune(pw))
		kinds := 0
		for _, set := range []string{"abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "0123456789"} {
			if strings.ContainsAny(pw, set) {
				kinds++
			}
		}
		if strings.IndexFunc(pw, func(r rune) bool {
			return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", r)
		}) >= 0 {
			kinds++
		}
		c.Strength = 2
		if n >= 16 || kinds >= 3 {
			c.Strength = 3
		}
		if n >= 20 && kinds >= 2 || n >= 16 && kinds >= 3 {
			c.Strength = 4
		}
	} else if c.Long {
		c.Strength = 1
	}
	return c
}

// FieldResult is the first problem with a step's fields, if any.
type FieldResult struct {
	Field string `json:"field,omitempty"`
	Msg   string `json:"msg,omitempty"`
}

func fieldResult(err error) FieldResult {
	if err == nil {
		return FieldResult{}
	}
	var fe *account.FieldError
	if errors.As(err, &fe) {
		return FieldResult{Field: fe.Field, Msg: fe.Msg}
	}
	return FieldResult{Msg: err.Error()}
}

// CheckAccountStep checks sign-up step 1: username, email, password.
func (a *App) CheckAccountStep(user, email, pw, again string) FieldResult {
	for _, err := range []error{account.CheckUser(user), account.CheckEmail(email), account.CheckPassword(pw, user, email)} {
		if err != nil {
			return fieldResult(err)
		}
	}
	if pw != again {
		return FieldResult{Field: "again", Msg: "The two passwords don't match."}
	}
	return FieldResult{}
}

// CheckQuestionsStep checks sign-up step 2 (and Settings › Change questions).
func (a *App) CheckQuestionsStep(q1, q2 int, a1, a2, pw string) FieldResult {
	if err := account.CheckQuestions([2]int{q1, q2}); err != nil {
		return fieldResult(err)
	}
	for i, ans := range []string{a1, a2} {
		if err := account.CheckAnswer([]string{"a1", "a2"}[i], ans, pw); err != nil {
			return fieldResult(err)
		}
	}
	return FieldResult{}
}

// SignUpCode makes the recovery code that sign-up shows once, to print. It is kept only until the
// account exists, and then only its hash.
func (a *App) SignUpCode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.signupCode == "" {
		a.signupCode = secure.NewCode()
	}
	return secure.FormatCode(a.signupCode)
}

func last4(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
	return strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(s)
}

// CheckCodeEnd checks the last 4 characters of the sign-up code (step 3).
func (a *App) CheckCodeEnd(typed string) FieldResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.signupCode == "" || last4(typed) != a.signupCode[len(a.signupCode)-4:] {
		return FieldResult{Field: "last4", Msg: account.ErrCodeMismatch.Error()}
	}
	return FieldResult{}
}

// SignUpForm is everything the 4 sign-up steps collect.
type SignUpForm struct {
	User     string `json:"user"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Q1       int    `json:"q1"`
	Q2       int    `json:"q2"`
	A1       string `json:"a1"`
	A2       string `json:"a2"`
	Last4    string `json:"last4"`
	PIN      string `json:"pin"`
	PIN2     string `json:"pin2"`
	Days     int    `json:"days"`
}

// SignUp makes the account (first start only) and opens the app.
func (a *App) SignUp(f SignUpForm) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	if a.signupCode == "" || last4(f.Last4) != a.signupCode[len(a.signupCode)-4:] {
		return Screen{Name: "signup", Msg: account.ErrCodeMismatch.Error(), Field: "last4"}
	}
	if f.PIN != f.PIN2 {
		return Screen{Name: "signup", Msg: "The two PINs don't match. Type both again.", Field: "pin2"}
	}
	v, err := a.core.Acct.SignUp(account.SignUp{User: f.User, Email: f.Email, Password: f.Password,
		Questions: [2]int{f.Q1, f.Q2}, Answers: [2]string{f.A1, f.A2}, Code: a.signupCode, PIN: f.PIN, SignInDays: f.Days})
	if err != nil {
		var fe *account.FieldError
		if errors.As(err, &fe) || errors.Is(err, account.ErrAccountExists) {
			return fieldScreen("signup", err)
		}
		return errScreen(a.core, err)
	}
	a.signupCode = ""
	a.sess = a.core.NewSession(v)
	a.wireSession(a.sess)
	a.afterOpen()
	return a.openScreen(true)
}

// ---- sign-in and the PIN ----

// SignIn checks the email and password. The PIN comes next.
func (a *App) SignIn(email, password string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	p, err := a.core.Acct.SignIn(email, password)
	var wp *account.WrongPasswordError
	var we *account.WaitError
	switch {
	case errors.As(err, &wp):
		s := a.signInScreen(wp.Error())
		if wp.WaitUntil.IsZero() && wp.Left > 0 {
			s.Msg += fmt.Sprintf(" %s before a wait starts.", triesLeft(wp.Left))
		}
		return s
	case errors.As(err, &we):
		return a.signInScreen(we.Error())
	case err != nil:
		return errScreen(a.core, err)
	}
	a.dropGates()
	a.pending = p
	return Screen{Name: "pin", Note: "Password accepted. Now your PIN."}
}

func triesLeft(n int) string {
	if n == 1 {
		return "1 try left"
	}
	return fmt.Sprintf("%d tries left", n)
}

func sixDigits(p string) bool {
	if len(p) != 6 {
		return false
	}
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// EnterPIN unlocks with the PIN (right after the password, or at a start or after a lock).
func (a *App) EnterPIN(pin string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	if a.sess != nil {
		return a.openScreen(false) // open already: a second unlock would leave the first key behind
	}
	if !sixDigits(pin) {
		return Screen{Name: "pin", Msg: "Use 6 digits."}
	}
	var o *account.Opened
	var err error
	if a.pending != nil {
		o, err = a.pending.PIN(pin)
	} else {
		o, err = a.core.Acct.Unlock(pin)
	}
	var wpin *account.WrongPINError
	switch {
	case errors.As(err, &wpin):
		return Screen{Name: "pin", Msg: wpin.Error()}
	case errors.Is(err, account.ErrSignInEnded), errors.Is(err, account.ErrSignInNeeded):
		a.dropGates()
		return a.signInScreen(err.Error())
	case err != nil:
		return errScreen(a.core, err)
	}
	a.dropGates() // o holds the key now: the sign-in, and an older unlock waiting for a new PIN, go
	if o.PINDue() {
		a.opened = o
		return Screen{Name: "newpin", Note: account.ErrPINDue.Error()}
	}
	return a.open(o)
}

// SetNewPIN sets the new PIN when one is due (every 30 days), then opens.
func (a *App) SetNewPIN(pin, again string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.opened == nil {
		return a.gate()
	}
	if err := account.CheckPIN(pin); err != nil {
		return fieldScreen("newpin", err)
	}
	if pin != again {
		return Screen{Name: "newpin", Msg: "The two PINs don't match. Type both again.", Field: "pin2"}
	}
	if err := a.opened.SetNewPIN(pin); err != nil {
		var fe *account.FieldError
		if errors.As(err, &fe) {
			return fieldScreen("newpin", err)
		}
		return errScreen(a.core, err)
	}
	return a.open(a.opened)
}

func (a *App) open(o *account.Opened) Screen {
	a.opened = nil
	v, err := o.Vault()
	if err != nil {
		wipeKey(o)
		return errScreen(a.core, err)
	}
	a.sess = a.core.NewSession(v)
	a.wireSession(a.sess)
	a.afterOpen()
	return a.openScreen(false)
}

// afterOpen runs once the vault is open: the settings, the live VPN states, the idle clock.
func (a *App) afterOpen() {
	a.forgetReset()
	p, err := prefs.Load(a.sess.Vault)
	if err != nil {
		a.core.Log.Error("app", "", "Settings couldn't be read, so the defaults are used: "+err.Error())
		p = prefs.Defaults()
	}
	a.prefs = p
	a.pruneHistory(a.sess, p.XferHistoryDays)
	a.lastTouch = time.Now()
	ctx, cancel := context.WithCancel(a.ctx)
	a.stopLive = cancel
	go a.vpnWatch(ctx, a.sess)
	go a.edits.restore()
}

func (a *App) endLive() {
	if a.stopLive != nil {
		a.stopLive()
		a.stopLive = nil
	}
	a.terms.stopTelemetry()
}

func (a *App) openScreen(first bool) Screen {
	in, err := a.core.Acct.Info()
	if err != nil {
		return errScreen(a.core, err)
	}
	p := a.prefs
	return Screen{Name: "open", User: in.User, Email: in.Email, MailSet: in.MailSet, FirstRun: first, Prefs: &p}
}

// ---- locking ----

var lockWhy = map[string]string{
	"manual":   "Locked with the lock button or Ctrl+Shift+L",
	"idle":     "Locked after %d minutes idle",
	"sleep":    "Locked: the computer went to sleep",
	"screen":   "Locked: the screen was locked",
	"pins":     "Locked after 5 wrong PINs",
	"password": "Locked: the password was changed",
}

// lockWait is how long a lock waits for the window to save what is being typed (a note, a setting).
// A sleep waits less: the computer may not wait for the window (see watchLock).
var (
	lockWait  = time.Second
	sleepWait = 200 * time.Millisecond
)

// beforeLock tells the window a lock is coming (app:willlock) and waits, up to lockWait, for it to
// call LockReady once it has saved. Call it without a.mu: saving needs it.
func (a *App) beforeLock() { a.beforeLockWithin(lockWait) }

func (a *App) beforeLockWithin(d time.Duration) {
	if a.ctx != nil {
		a.waitReady(func() { a.emit("app:willlock") }, d)
	}
}

// lockWaitFor is how long a lock for this reason waits for the window.
func lockWaitFor(why string) time.Duration {
	if why == "sleep" {
		return sleepWait
	}
	return lockWait
}

// waitReady calls tell, then waits up to d for LockReady. A second lock while one waits shares its
// wait and doesn't tell the window again.
func (a *App) waitReady(tell func(), d time.Duration) {
	a.readyMu.Lock()
	ch, mine := a.ready, false
	if ch == nil {
		ch, mine = make(chan struct{}), true
		a.ready = ch
	}
	a.readyMu.Unlock()
	if mine {
		tell()
	}
	select {
	case <-ch:
	case <-time.After(d): // the window didn't answer: lock anyway
	}
	if mine {
		a.readyMu.Lock()
		if a.ready == ch {
			a.ready = nil
		}
		a.readyMu.Unlock()
	}
}

// LockReady is the window's answer to app:willlock: what was typed is saved.
func (a *App) LockReady() {
	a.readyMu.Lock()
	defer a.readyMu.Unlock()
	if a.ready != nil {
		close(a.ready)
		a.ready = nil
	}
}

// isOpen says whether the vault is open now.
func (a *App) isOpen() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sess != nil
}

// lockLocked wipes the vault key. Sessions go on behind the lock; nothing can be seen or typed until
// the PIN. The caller holds a.mu.
func (a *App) lockLocked(why string) bool {
	if a.sess == nil {
		return false
	}
	a.endLive()
	a.sess.Lock()
	a.sess = nil
	a.dropCodeChange()
	// a viewer's window is outside the lock's reach: its desktop closes (not under a.mu: stopping a
	// tunnel releases its connection, which reads the settings)
	go a.closeDisplays("the app locked")
	msg := lockWhy[why]
	if msg == "" {
		msg = "Locked"
	}
	if why == "idle" {
		msg = fmt.Sprintf(msg, a.prefs.LockMinutes)
	}
	a.core.Log.Info("account", "", msg)
	return true
}

// Lock locks now (the lock button or Ctrl+Shift+L).
func (a *App) Lock() Screen {
	if a.isOpen() {
		a.beforeLock()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	a.lockLocked("manual")
	return a.gate()
}

// lockFor locks for a reason the window didn't see (idle, sleep, screen lock) and tells it.
func (a *App) lockFor(why string) {
	a.mu.Lock()
	due := a.core != nil && a.sess != nil && (why == "idle" || a.prefs.LockOnSleep)
	a.mu.Unlock()
	if !due {
		return
	}
	a.beforeLockWithin(lockWaitFor(why))
	a.mu.Lock()
	if a.core == nil || !a.lockLocked(why) {
		a.mu.Unlock()
		return
	}
	scr := a.gate()
	a.mu.Unlock()
	a.emit("app:screen", scr)
}

// Touch tells the app the person is here (a key or a mouse move), at most every few seconds.
func (a *App) Touch() {
	a.mu.Lock()
	a.lastTouch = time.Now()
	a.mu.Unlock()
}

// idleWatch locks after the chosen idle time (5 to 30 minutes).
func (a *App) idleWatch(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.mu.Lock()
			due := a.sess != nil && time.Since(a.lastTouch) >= time.Duration(a.prefs.LockMinutes)*idleUnit
			a.mu.Unlock()
			if due {
				a.lockFor("idle")
			}
		}
	}
}

// SignOut ends the sign-in: open sessions close, and the password is needed next.
func (a *App) SignOut() Screen {
	a.closeDisplays("you signed out")
	a.fwd.stopAll()
	a.edits.stopAll()
	a.terms.closeAll(usage.Closed)
	a.eng.CancelAll(3 * time.Second)
	a.filesClose()
	a.closeTests()
	a.terms.waitClosed(2 * time.Second)
	a.pool.CloseAll()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	a.dropCodeChange()
	if a.sess != nil {
		a.endLive()
		a.sess.Lock()
		a.sess = nil
	}
	a.dropGates()
	if err := a.core.Acct.SignOut(); err != nil {
		return errScreen(a.core, err)
	}
	return a.signInScreen("")
}

// ---- forgot password: answers or the code, then the email link ----

func maskEmail(e string) string {
	local, domain, ok := strings.Cut(e, "@")
	if !ok || local == "" {
		return e
	}
	r := []rune(local)
	return string(r[0]) + "•••@" + domain
}

// wipeKey wipes the vault key a sign-in half done, an unlock waiting for a new PIN or a new recovery
// code still holds, when its type can (Cancel or Close).
func wipeKey(x interface{}) {
	switch k := x.(type) {
	case interface{ Cancel() }:
		k.Cancel()
	case interface{ Close() }:
		k.Close()
	}
}

// dropGates forgets a password accepted before its PIN, and a PIN accepted before its new PIN.
// The caller holds a.mu.
func (a *App) dropGates() {
	if a.pending != nil {
		wipeKey(a.pending)
	}
	if a.opened != nil {
		wipeKey(a.opened)
	}
	a.pending, a.opened = nil, nil
}

// dropCodeChange forgets a new recovery code that was printed but not confirmed (the old one keeps
// working). The caller holds a.mu.
func (a *App) dropCodeChange() {
	if a.codeChange != nil {
		wipeKey(a.codeChange)
		a.codeChange = nil
	}
}

// dropKeys forgets every key held outside the vault. The caller holds a.mu.
func (a *App) dropKeys() {
	a.dropGates()
	a.dropCodeChange()
}

func (a *App) forgetReset() {
	if a.recovery != nil {
		a.recovery.Cancel()
		a.recovery = nil
	}
	a.linkToken = ""
}

// ForgotStart checks the email and shows its 2 questions.
func (a *App) ForgotStart(email string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	if err := account.CheckEmail(email); err != nil {
		return fieldScreen("forgot", err)
	}
	in, err := a.core.Acct.Info()
	if err != nil {
		return errScreen(a.core, err)
	}
	if account.NormEmail(email) != in.Email {
		return Screen{Name: "forgot", Msg: "No account with that email on this computer.", Field: "email"}
	}
	if !in.MailSet {
		return Screen{Name: "forgot", Msg: account.ErrNoMailAccount.Error(), Field: "email",
			Hint: "It is set up in Settings › Account while signed in. Without it, a forgotten password can't be reset on this computer."}
	}
	return Screen{Name: "forgot", Questions: in.Questions[:], Email: maskEmail(in.Email)}
}

// ForgotRecover takes the 2 answers, or the printed code when code isn't empty, and emails the
// reset link.
func (a *App) ForgotRecover(email, a1, a2, code string) Screen {
	a.mu.Lock()
	if a.core == nil {
		a.mu.Unlock()
		return Screen{Name: "error", Msg: "Not started."}
	}
	in, _ := a.core.Acct.Info()
	r, err := a.core.Acct.Recover(email, [2]string{a1, a2}, code)
	if err != nil {
		a.mu.Unlock()
		return a.recoverError("forgot", err, in)
	}
	a.forgetReset()
	a.recovery = r
	a.mu.Unlock()
	return a.sendLink()
}

func (a *App) recoverError(name string, err error, in account.Info) Screen {
	var we *account.WrongRecoveryError
	var pe *account.PausedError
	var fe *account.FieldError
	s := Screen{Name: name, Questions: in.Questions[:], Email: maskEmail(in.Email)}
	switch {
	case errors.As(err, &we):
		s.Msg = we.Error()
		s.Field = map[bool]string{true: "code", false: "a1"}[we.Code]
	case errors.As(err, &pe):
		s.Msg = pe.Error()
	case errors.As(err, &fe):
		s.Msg, s.Field = fe.Msg, fe.Field
	default:
		return errScreen(a.core, err)
	}
	return s
}

// sendLink makes a new link and emails it. The lock isn't held while the mail goes out.
func (a *App) sendLink() Screen {
	a.mu.Lock()
	r := a.recovery
	if r == nil {
		a.mu.Unlock()
		return Screen{Name: "forgot", Msg: account.ErrResetFinished.Error()}
	}
	l, err := r.NewLink()
	to, _ := r.Email()
	acct := a.core.Acct
	log := a.core.Log
	a.mu.Unlock()
	sent := Screen{Name: "forgot-sent", Email: maskEmail(to)}
	var wl *account.WaitLinkError
	switch {
	case errors.As(err, &wl):
		sent.Msg, sent.ResendAt = wl.Error(), wl.Until.UnixMilli()
		return sent
	case err != nil:
		return Screen{Name: "forgot", Msg: err.Error()}
	}
	log.Hide(l.Token, l.Code)
	defer log.Unhide(l.Token, l.Code)
	if err := sendResetEmail(a.ctx, acct, to, l); err != nil {
		log.Error("account", "", "The reset email couldn't be sent: "+err.Error())
		return Screen{Name: "forgot-sent", Email: maskEmail(to), Msg: err.Error(), Hint: mailHint(err),
			ResendAt: time.Now().Add(account.LinkGap).UnixMilli()}
	}
	log.Info("account", "", "Reset link emailed to "+maskEmail(to))
	sent.Expires = l.Expires.UnixMilli()
	sent.ResendAt = time.Now().Add(account.LinkGap).UnixMilli()
	return sent
}

// ForgotResend sends a new link; the older one stops working.
func (a *App) ForgotResend() Screen { return a.sendLink() }

// ForgotCode takes the 6-digit code from the email when the link doesn't open the app.
func (a *App) ForgotCode(code string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.recovery
	if r == nil {
		return Screen{Name: "forgot", Msg: account.ErrResetFinished.Error()}
	}
	to, _ := r.Email()
	if err := r.OpenCode(code); err != nil {
		var wc *account.WrongCodeError
		s := Screen{Name: "forgot-sent", Email: maskEmail(to), Msg: err.Error(), Field: "code6"}
		if !errors.As(err, &wc) && !errors.As(err, new(*account.FieldError)) {
			s.Field = ""
		}
		return s
	}
	return Screen{Name: "reset", Email: maskEmail(to)}
}

// ForgotCancel stops a reset: the opened vault key is forgotten.
func (a *App) ForgotCancel() Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.forgetReset()
	if a.core == nil {
		return Screen{Name: "error", Msg: "Not started."}
	}
	return a.gate()
}

// openLink handles a reset link from the email (the app was started with it, or it came from a
// second start).
func (a *App) openLink(raw string) {
	tok, ok := account.ParseLink(raw)
	if !ok {
		return
	}
	a.mu.Lock()
	if a.core == nil {
		a.startLink = tok // Start shows it
		a.mu.Unlock()
		return
	}
	if a.sess != nil {
		a.mu.Unlock()
		a.emit("app:notice", "You're signed in, so this reset link isn't needed. To change your password, use Settings › Account.")
		return
	}
	scr := a.linkScreen(tok)
	a.mu.Unlock()
	a.emit("app:screen", scr)
}

// linkScreen decides what a reset link shows while the app is locked. The caller holds a.mu.
func (a *App) linkScreen(tok string) Screen {
	in, err := a.core.Acct.Info()
	if err != nil {
		return errScreen(a.core, err)
	}
	if a.recovery != nil {
		if err := a.recovery.OpenLink(tok); err == nil {
			return Screen{Name: "reset", Email: maskEmail(in.Email)}
		}
	}
	switch err := a.core.Acct.LinkState(tok); {
	case errors.Is(err, account.ErrLinkExpired):
		return Screen{Name: "reset-expired", Msg: err.Error(), Email: maskEmail(in.Email)}
	case err != nil:
		return Screen{Name: "reset-expired", Msg: err.Error(), Email: maskEmail(in.Email)}
	}
	// the app was closed after the email went out: the answers or the code again, then the password
	a.forgetReset()
	a.linkToken = tok
	return Screen{Name: "reset-verify", Questions: in.Questions[:], Email: maskEmail(in.Email)}
}

// ResetVerify takes the answers or the code again when the link came after a restart.
func (a *App) ResetVerify(a1, a2, code string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core == nil || a.linkToken == "" {
		return Screen{Name: "forgot", Msg: account.ErrResetFinished.Error()}
	}
	in, err := a.core.Acct.Info()
	if err != nil {
		return errScreen(a.core, err)
	}
	r, err := a.core.Acct.Recover(in.Email, [2]string{a1, a2}, code)
	if err != nil {
		return a.recoverError("reset-verify", err, in)
	}
	if err := r.OpenLink(a.linkToken); err != nil {
		r.Cancel()
		a.linkToken = ""
		return Screen{Name: "reset-expired", Msg: err.Error(), Email: maskEmail(in.Email)}
	}
	a.linkToken = ""
	a.recovery = r
	return Screen{Name: "reset", Email: maskEmail(in.Email)}
}

// ResetPassword sets the new password. Saved logins and notes stay; then sign in again.
// ResetPassword sets the new password and the new PIN that end a reset by email.
func (a *App) ResetPassword(pw, again, pin, pin2 string) Screen {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.recovery
	if r == nil || !r.Linked() {
		return Screen{Name: "forgot", Msg: account.ErrResetFinished.Error()}
	}
	to, _ := r.Email()
	if pw != again {
		return Screen{Name: "reset", Email: maskEmail(to), Msg: "The two passwords don't match.", Field: "again"}
	}
	if pin != pin2 {
		return Screen{Name: "reset", Email: maskEmail(to), Msg: "The two PINs don't match. Type both again.", Field: "pin2"}
	}
	if err := r.SetPassword(pw, pin); err != nil {
		var fe *account.FieldError
		if errors.As(err, &fe) {
			s := fieldScreen("reset", err)
			s.Email = maskEmail(to)
			return s
		}
		return errScreen(a.core, err)
	}
	a.recovery = nil
	return Screen{Name: "reset-done", Email: maskEmail(to)}
}
