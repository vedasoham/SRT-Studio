package account

import (
	"time"

	"srtstudio/internal/secure"
	"srtstudio/internal/vault"
)

// Changes made in Settings › Account: the password, the sign-in email and the security questions.
// Each needs the open vault and the current password; a wrong password counts as at sign-in.

// countWrongPw counts a wrong password. From the 5th, a wait starts that doubles each time. If a
// wait was started meanwhile (in another process), it isn't counted and the WaitError is returned,
// the same answer a right password gets then.
func (m *Manager) countWrongPw(now time.Time) (*WrongPasswordError, error) {
	var werr *WrongPasswordError
	err := m.update(func(r *Record) error {
		if r.PwWaitUntil > now.UnixMilli() {
			return &WaitError{time.UnixMilli(r.PwWaitUntil)}
		}
		r.WrongPw++
		werr = &WrongPasswordError{Left: max(0, FreeWrongPw-r.WrongPw)}
		if r.WrongPw >= FreeWrongPw {
			wait := min(time.Minute<<min(r.WrongPw-FreeWrongPw, 20), maxPwWait)
			werr.WaitUntil = now.Add(wait)
			r.PwWaitUntil = werr.WaitUntil.UnixMilli()
		}
		return nil
	})
	return werr, err
}

// checkPw checks the app password for a change in Settings and returns its master key.
func (m *Manager) checkPw(rec *Record, password string) ([]byte, error) {
	now := m.now()
	if rec.PwWaitUntil > now.UnixMilli() {
		return nil, &WaitError{time.UnixMilli(rec.PwWaitUntil)}
	}
	mp := m.master("password", rec.Password, []byte(password))
	if secure.Equal(checkOf("password", mp), rec.Password.Check) {
		err := m.update(func(r *Record) error {
			if r.PwWaitUntil > now.UnixMilli() { // wrong tries made meanwhile, in another process
				return &WaitError{time.UnixMilli(r.PwWaitUntil)}
			}
			if r.WrongPw == 0 && r.PwWaitUntil == 0 {
				return errKeep
			}
			r.WrongPw, r.PwWaitUntil = 0, 0
			return nil
		})
		if err != nil {
			secure.Wipe(mp)
			return nil, err
		}
		return mp, nil
	}
	secure.Wipe(mp)
	werr, err := m.countWrongPw(now)
	if err != nil {
		return nil, err
	}
	m.event("warn", "Wrong password in Settings")
	return nil, werr
}

// ChangePassword sets a new password after checking the current one. The sign-in ends, so the app
// asks for the new password next (requirement A3). Saved logins, notes and the PIN stay.
func (m *Manager) ChangePassword(v *vault.Vault, current, newPassword string) error {
	if v == nil {
		return vault.ErrClosed
	}
	vk, err := v.Key()
	if err != nil {
		return err
	}
	defer secure.Wipe(vk)
	rec, err := m.load()
	if err != nil {
		return err
	}
	mp, err := m.checkPw(rec, current)
	if err != nil {
		return err
	}
	secure.Wipe(mp)
	if err := CheckPassword(newPassword, rec.User, rec.Email); err != nil {
		return err
	}
	if newPassword == current {
		return fieldErr("password", "Choose a new password, not the one you use now.")
	}
	s := newSecret(m.opt.Params)
	mpn := m.master("password", s, []byte(newPassword))
	defer secure.Wipe(mpn)
	s.Check = checkOf("password", mpn)
	now := m.now()
	if err := m.update(func(x *Record) error {
		x.Password = s
		setWrap(x, "A", kekOf("password", mpn, nil), vk)
		x.PwChanged = now.UnixMilli()
		x.WrongPw, x.PwWaitUntil = 0, 0
		return nil
	}); err != nil {
		return err
	}
	if err := m.endSignIn(""); err != nil {
		return err
	}
	m.event("info", "Password changed; sign in again with the new one")
	return nil
}

// ChangeEmail changes the sign-in email (where reset links go) after checking the password.
func (m *Manager) ChangeEmail(v *vault.Vault, password, newEmail string) error {
	if _, err := m.vaultOpen(v); err != nil {
		return err
	}
	rec, err := m.load()
	if err != nil {
		return err
	}
	if err := CheckEmail(newEmail); err != nil {
		return err
	}
	if NormEmail(newEmail) == rec.Email {
		return fieldErr("email", "That's the email you use now.")
	}
	mp, err := m.checkPw(rec, password)
	if err != nil {
		return err
	}
	secure.Wipe(mp)
	if err := m.update(func(x *Record) error { x.Email = NormEmail(newEmail); return nil }); err != nil {
		return err
	}
	m.event("info", "Sign-in email changed")
	return nil
}

// ChangeQuestions replaces the 2 security questions and their answers (a new Wrap C) after checking
// the password. The printed recovery code keeps working.
func (m *Manager) ChangeQuestions(v *vault.Vault, password string, q [2]int, answers [2]string) error {
	if v == nil {
		return vault.ErrClosed
	}
	vk, err := v.Key()
	if err != nil {
		return err
	}
	defer secure.Wipe(vk)
	rec, err := m.load()
	if err != nil {
		return err
	}
	if err := CheckQuestions(q); err != nil {
		return err
	}
	for i, a := range answers {
		if err := CheckAnswer([]string{"a1", "a2"}[i], a, password); err != nil {
			return err
		}
	}
	mp, err := m.checkPw(rec, password)
	if err != nil {
		return err
	}
	secure.Wipe(mp)
	s := newSecret(m.opt.Params)
	ma := m.master("answers", s, answersInput(answers))
	defer secure.Wipe(ma)
	if err := m.update(func(x *Record) error {
		x.Questions = q
		x.Answers = s
		setWrap(x, "C", kekOf("answers", ma, nil), vk)
		return nil
	}); err != nil {
		return err
	}
	m.event("info", "Security questions changed")
	return nil
}
