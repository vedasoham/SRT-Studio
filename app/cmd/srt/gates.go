package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"srtstudio/internal/account"
	"srtstudio/internal/core"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
)

// open passes the gates of Figure 2: sign-up on first start, the password every 3 or 4 days, the
// PIN every time, and a new PIN every 30 days. Every command that touches the vault starts here.
func open(app *core.App) (*core.Session, error) {
	gate, err := app.Acct.Start()
	if err != nil {
		return nil, startError(app, err)
	}
	switch gate {
	case account.GateSignUp:
		return signUp(app)
	case account.GateSignIn:
		con.println("Your sign-in has ended (it lasts 3 or 4 days). Sign in with your email and password.")
		return signIn(app)
	}
	return pinGate(app)
}

// userError is an error that has already been explained to the person.
type userError struct{ msg, hint string }

func (e *userError) Error() string { return e.msg }

func startError(app *core.App, err error) error {
	switch {
	case errors.Is(err, store.ErrTampered):
		return &userError{"SRT Studio won't open: the data file was changed outside the app.",
			"Nothing was opened or changed. If you didn't edit " + app.DB.Path() + ", someone else may have."}
	case errors.Is(err, store.ErrRolledBack):
		return &userError{"SRT Studio won't open: the data file is an older or different copy than the one it last saved.",
			"After a crash or a back-up you put back yourself, accept it with: srt check -accept (asks for your password)."}
	case errors.Is(err, account.ErrNoDeviceSecret):
		return &userError{err.Error(), "On a new computer, an encrypted back-up will bring your data over (milestone 6)."}
	}
	return err
}

func signUp(app *core.App) (*core.Session, error) {
	con.printf("\n%s\n", con.title("SRT Studio · first start"))
	con.println("Make your account. Nothing opens until it exists. Press Ctrl-C to stop at any time.")

	s := account.SignUp{}
	var err error
	con.printf("\n%s\n", con.bold("Step 1 of 4 · Account"))
	for {
		if s.User, err = con.line("  Username: "); err != nil {
			return nil, err
		}
		if e := account.CheckUser(s.User); e != nil {
			con.printf("  %s\n", con.warn(e.Error()))
			continue
		}
		break
	}
	for {
		if s.Email, err = con.line("  Email (your sign-in ID): "); err != nil {
			return nil, err
		}
		if e := account.CheckEmail(s.Email); e != nil {
			con.printf("  %s\n", con.warn(e.Error()))
			continue
		}
		break
	}
	con.printf("  %s\n", con.dim("Password: at least 12 characters, not your email or username, not a common password."))
	for {
		if s.Password, err = con.secret("  Password: "); err != nil {
			return nil, err
		}
		if e := account.CheckPassword(s.Password, s.User, s.Email); e != nil {
			con.printf("  %s\n", con.warn(e.Error()))
			continue
		}
		again, err := con.secret("  Password again: ")
		if err != nil {
			return nil, err
		}
		if again != s.Password {
			con.printf("  %s\n", con.warn("The two passwords don't match. Type them again."))
			continue
		}
		break
	}

	con.printf("\n%s\n", con.bold("Step 2 of 4 · Security questions"))
	con.println("  Choose 2. Your answers are asked before a reset link is sent; only their hashes are kept.")
	for i, q := range account.Questions {
		con.printf("  %s  %s\n", con.dim(fmt.Sprint(i+1)), q)
	}
	for k := range 2 {
		for {
			n, err := con.number(fmt.Sprintf("  %s question (1-8):", []string{"First", "Second"}[k]), 1, 8, 0)
			if err != nil {
				return nil, err
			}
			if k == 1 && n-1 == s.Questions[0] {
				con.printf("  %s\n", con.warn("Pick a different question."))
				continue
			}
			s.Questions[k] = n - 1
			break
		}
		for {
			a, err := con.line("  Answer: ")
			if err != nil {
				return nil, err
			}
			if e := account.CheckAnswer("a", a, s.Password); e != nil {
				con.printf("  %s\n", con.warn(e.Error()))
				continue
			}
			s.Answers[k] = a
			break
		}
	}

	con.printf("\n%s\n", con.bold("Step 3 of 4 · Recovery code"))
	s.Code = secure.NewCode()
	if err := showCode(s.Code, s.Email); err != nil {
		return nil, err
	}

	con.printf("\n%s\n", con.bold("Step 4 of 4 · PIN"))
	con.println("  6 digits, asked at every start. Not a simple pattern like 123456 or 111111.")
	if s.PIN, err = newPINLoop(func(p string) error { return account.CheckPIN(p) }); err != nil {
		return nil, err
	}

	v, err := app.Acct.SignUp(s)
	if err != nil {
		return nil, err
	}
	con.printf("\n%s Your account is ready. The PIN is asked at every start; the password every %d days.\n\n",
		con.good("✓"), account.DefaultSignInDay)
	return app.NewSession(v), nil
}

// showCode shows the recovery code once, on the terminal's second screen so it doesn't stay in the
// scrollback, and asks for its last 4 characters.
func showCode(code, email string) error {
	alt := con.tty && term.IsTerminal(int(os.Stderr.Fd()))
	if alt {
		con.printf("\x1b[?1049h\x1b[H\x1b[2J")
		defer con.printf("\x1b[?1049l")
	}
	f := secure.FormatCode(code)
	con.printf("\n  %s\n\n", con.bold("Print or write down your recovery code"))
	con.println("  If you forget your password, this code can stand in for your 2 answers.")
	con.println("  You see it only now. The app keeps no copy.")
	con.printf("\n      %s\n      %s\n\n", con.bold(f[:14]), con.bold(f[15:]))
	con.printf("  %s\n", con.dim("For "+account.NormEmail(email)+" · works only with the reset link from that email, on this computer."))
	con.printf("  %s\n\n", con.dim("Keep it on paper, away from this computer. Capitals and dashes don't matter."))
	for {
		l, err := con.line("  Type its last 4 characters: ")
		if err != nil {
			return err
		}
		l = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(l), "-", ""))
		l = strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(l)
		if l == code[len(code)-4:] {
			break
		}
		con.printf("  %s\n", con.warn("That isn't how the code ends. Look at the last group again."))
	}
	if !alt {
		con.println("  Got it.")
	}
	return nil
}

// newPINLoop asks for a new PIN twice until it is accepted.
func newPINLoop(check func(string) error) (string, error) {
	for {
		p, err := con.pin("  New PIN: ")
		if err != nil {
			return "", err
		}
		if e := check(p); e != nil {
			con.printf("  %s\n", con.warn(e.Error()))
			continue
		}
		again, err := con.pin("  New PIN again: ")
		if err != nil {
			return "", err
		}
		if again != p {
			con.printf("  %s\n", con.warn("Doesn't match the new PIN. Type both again."))
			continue
		}
		return p, nil
	}
}

func signIn(app *core.App) (*core.Session, error) {
	for {
		email, err := con.line("Email: ")
		if err != nil {
			return nil, err
		}
		pw, err := con.secret("Password: ")
		if err != nil {
			return nil, err
		}
		p, err := app.Acct.SignIn(email, pw)
		var wp *account.WrongPasswordError
		var we *account.WaitError
		switch {
		case errors.As(err, &wp):
			con.printf("%s\n", con.warn(wp.Error()))
			if !wp.WaitUntil.IsZero() {
				return nil, &userError{"Signing in is paused.", "Try again after " + wp.WaitUntil.Format("15:04") + "."}
			}
			continue
		case errors.As(err, &we):
			return nil, &userError{we.Error(), ""}
		case err != nil:
			return nil, startError(app, err)
		}
		for {
			pin, err := con.pin("PIN: ")
			if err != nil {
				return nil, err
			}
			o, err := p.PIN(pin)
			var wpin *account.WrongPINError
			if errors.As(err, &wpin) {
				con.printf("%s\n", con.warn(wpin.Error()))
				continue
			}
			if errors.Is(err, account.ErrSignInEnded) {
				con.printf("%s\n", con.warn(err.Error()))
				break // back to the password
			}
			if err != nil {
				return nil, startError(app, err)
			}
			return finishOpen(app, o)
		}
	}
}

func pinGate(app *core.App) (*core.Session, error) {
	for {
		pin, err := con.pin("PIN: ")
		if err != nil {
			return nil, err
		}
		o, err := app.Acct.Unlock(pin)
		var wpin *account.WrongPINError
		switch {
		case errors.As(err, &wpin):
			con.printf("%s\n", con.warn(wpin.Error()))
			continue
		case errors.Is(err, account.ErrSignInEnded), errors.Is(err, account.ErrSignInNeeded):
			con.printf("%s\n", con.warn(err.Error()))
			return signIn(app)
		case err != nil:
			return nil, startError(app, err)
		}
		return finishOpen(app, o)
	}
}

// finishOpen sets the new PIN when one is due, then opens the vault.
func finishOpen(app *core.App, o *account.Opened) (*core.Session, error) {
	if o.PINDue() {
		con.printf("%s\n", con.bold(account.ErrPINDue.Error()))
		con.println("  Not one of your last 3 PINs, and not a simple pattern like 123456 or 111111.")
		for {
			p, err := newPINLoop(account.CheckPIN)
			if err != nil {
				return nil, err
			}
			if err := o.SetNewPIN(p); err != nil {
				con.printf("  %s\n", con.warn(err.Error()))
				continue
			}
			due := time.Now().Add(account.PINLifetime)
			con.printf("%s New PIN set. It lasts 30 days, until %s.\n", con.good("✓"), due.Format("Mon, Jan 2"))
			break
		}
	}
	v, err := o.Vault()
	if err != nil {
		return nil, err
	}
	return app.NewSession(v), nil
}
