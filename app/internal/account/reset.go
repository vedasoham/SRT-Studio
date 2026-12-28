package account

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"srtstudio/internal/keyring"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

// Password reset by email (requirement A6). After the 2 answers or the printed code open Wrap C or D
// (Recover), a link is emailed to the account's address: srtstudio://reset/TOKEN opens a private
// page in the app. The same email carries a 6-digit code for when the link doesn't open the app.
// Both work once, for 15 minutes, and only on this computer; 5 wrong codes spend the link, and 10
// wrong codes over all links pause links and codes for a day. Only checks of the token and the code
// are kept, in the sealed account record.
//
// The mail account that sends the links is set up in Settings while signed in, and can be read while
// signed out (a reset needs it). It can't be set up from the reset pages: a mail server chosen there
// would see the link, so the email would prove nothing.

// LinkScheme is the scheme of reset links; the app is registered as its handler.
const LinkScheme = "srtstudio"

// Limits of reset links.
const (
	LinkLifetime = 15 * time.Minute
	MaxCodeTries = 5
	LinkGap      = time.Minute // between two links
	MaxLinks     = 5           // links in one reset
	MaxCodeWrong = 10          // wrong codes over all links before the pause
	CodePause    = 24 * time.Hour
)

const itemMailPassword = "mail-password"

var (
	ErrLinkNeeded    = errors.New("Open the link from the reset email, or type its 6-digit code, first.")
	ErrResetFinished = errors.New("This reset is finished. Start again from Forgot password.")
	ErrLinkGone      = errors.New("This reset link doesn't work any more: it was used, a newer link replaced it, or it isn't complete.")
	ErrLinkExpired   = errors.New("This reset link has expired. Links work for 15 minutes.")
	ErrTooManyLinks  = errors.New("That's 5 links for this reset. Start again from Forgot password.")
	ErrCodeSpent     = errors.New("No tries left: this link and its code are spent. Send a new link.")
	ErrNoMailAccount = errors.New("Password reset by email isn't set up on this computer, so no link can be sent.")
)

// WaitLinkError: another link can be sent after Until.
type WaitLinkError struct{ Until time.Time }

func (e *WaitLinkError) Error() string {
	s := int(time.Until(e.Until).Round(time.Second).Seconds())
	return fmt.Sprintf("A link was sent a moment ago. You can send another in %d seconds.", max(s, 1))
}

// CodesPausedError: too many wrong codes from reset emails; no links or codes until Until.
type CodesPausedError struct{ Until time.Time }

func (e *CodesPausedError) Error() string {
	return "Too many wrong codes from reset emails. For your safety, reset links and codes are paused until " +
		e.Until.Format("Mon 15:04") + "."
}

func (m *Manager) codesPaused(rec *Record) error {
	if rec.CodePauseUntil > m.now().UnixMilli() {
		return &CodesPausedError{time.UnixMilli(rec.CodePauseUntil)}
	}
	return nil
}

// WrongCodeError: a wrong 6-digit code, with the tries left before the link is spent.
type WrongCodeError struct{ Left int }

func (e *WrongCodeError) Error() string {
	return fmt.Sprintf("That code doesn't match the newest email. %s.", tries(e.Left))
}

// resetLink is the newest link, as stored: a MAC of its token and a hash of its code.
type resetLink struct {
	MAC     []byte `json:"mac"`
	Code    Secret `json:"code"`
	Made    int64  `json:"made"`
	Expires int64  `json:"expires"`
	Tries   int    `json:"tries"` // wrong codes so far
}

// Link is what the reset email carries.
type Link struct {
	Token   string
	Code    string // 6 digits
	Expires time.Time
}

// URL is the link to put in the email.
func (l *Link) URL() string { return LinkScheme + "://reset/" + l.Token }

// ParseLink takes the token out of a reset link (srtstudio://reset/TOKEN). ok is false for
// anything else.
func ParseLink(s string) (token string, ok bool) {
	s = strings.TrimSpace(s)
	const prefix = LinkScheme + "://reset/"
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	token = strings.TrimRight(s[len(prefix):], "/")
	return token, validToken(token)
}

func validToken(t string) bool {
	if len(t) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(t)
	return err == nil && len(b) == 32
}

func (m *Manager) linkMAC(token string) []byte {
	k := secure.Derive(m.ds, nil, "rc/reset/link/v1")
	defer secure.Wipe(k)
	return secure.MAC(k, []byte("rc-link-v1"), []byte(token))
}

// sixDigits draws a uniform code from 000000 to 999999.
func sixDigits() string {
	const limit = 4294000000 // the largest multiple of 1,000,000 below 2^32
	for {
		n := binary.BigEndian.Uint32(secure.Random(4))
		if n < limit {
			return fmt.Sprintf("%06d", n%1000000)
		}
	}
}

// NewLink makes the reset link and its code, for the email. A newer link replaces the older one.
func (r *Recovery) NewLink() (*Link, error) {
	m := r.m
	if r.vk == nil {
		return nil, ErrResetFinished
	}
	if r.links >= MaxLinks {
		return nil, ErrTooManyLinks
	}
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	if rec.Mail == nil {
		return nil, ErrNoMailAccount
	}
	if err := m.codesPaused(rec); err != nil {
		return nil, err
	}
	now := m.now()
	if rec.Link != nil && now.Sub(time.UnixMilli(rec.Link.Made)) < LinkGap {
		return nil, &WaitLinkError{time.UnixMilli(rec.Link.Made).Add(LinkGap)}
	}
	tok := base64.RawURLEncoding.EncodeToString(secure.Random(32))
	code := sixDigits()
	cs := newSecret(m.opt.CodeParams)
	mc := m.master("reset-code", cs, []byte(code))
	cs.Check = checkOf("reset-code", mc)
	secure.Wipe(mc)
	l := &resetLink{MAC: m.linkMAC(tok), Code: cs, Made: now.UnixMilli(), Expires: now.Add(LinkLifetime).UnixMilli()}
	if err := m.update(func(x *Record) error { x.Link = l; return nil }); err != nil {
		return nil, err
	}
	r.links++
	r.linked = false
	m.event("info", "Reset link made: it works once, for 15 minutes")
	return &Link{Token: tok, Code: code, Expires: time.UnixMilli(l.Expires)}, nil
}

// LinkState checks a link from the email without using it: nil while it can still be used,
// else ErrLinkExpired or ErrLinkGone.
func (m *Manager) LinkState(token string) error {
	rec, err := m.load()
	if err != nil {
		return err
	}
	return m.checkLink(rec, token)
}

func (m *Manager) checkLink(rec *Record, token string) error {
	if !validToken(token) || rec.Link == nil || !secure.Equal(m.linkMAC(token), rec.Link.MAC) {
		return ErrLinkGone
	}
	if m.now().UnixMilli() >= rec.Link.Expires {
		return ErrLinkExpired
	}
	return nil
}

// OpenLink accepts the link from the email; the new password can be set next.
func (r *Recovery) OpenLink(token string) error {
	if r.vk == nil {
		return ErrResetFinished
	}
	rec, err := r.m.load()
	if err != nil {
		return err
	}
	if err := r.m.checkLink(rec, token); err != nil {
		return err
	}
	r.linked = true
	return nil
}

// OpenCode accepts the 6-digit code from the email in place of the link. 5 wrong codes spend the link.
func (r *Recovery) OpenCode(code string) error {
	m := r.m
	if r.vk == nil {
		return ErrResetFinished
	}
	code = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code))
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return fieldErr("code", "Type the 6 digits from the email.") // a typing slip isn't a try
	}
	rec, err := m.load()
	if err != nil {
		return err
	}
	if err := m.codesPaused(rec); err != nil {
		return err
	}
	if rec.Link == nil {
		return ErrLinkGone
	}
	if m.now().UnixMilli() >= rec.Link.Expires {
		return ErrLinkExpired
	}
	mc := m.master("reset-code", rec.Link.Code, []byte(code))
	ok := secure.Equal(checkOf("reset-code", mc), rec.Link.Code.Check)
	secure.Wipe(mc)
	now := m.now()
	left, paused := 0, false
	// settled inside the write lock, so tries made at the same time all count
	if err := m.update(func(x *Record) error {
		if x.Link == nil || !secure.Equal(x.Link.MAC, rec.Link.MAC) {
			return ErrLinkGone // spent or replaced meanwhile
		}
		if err := m.codesPaused(x); err != nil {
			return err
		}
		if ok {
			return errKeep
		}
		x.Link.Tries++
		left = MaxCodeTries - x.Link.Tries
		x.CodeWrong++
		if x.CodeWrong >= MaxCodeWrong {
			x.CodeWrong, x.CodePauseUntil, paused = 0, now.Add(CodePause).UnixMilli(), true
			left = 0
		}
		if left <= 0 {
			x.Link = nil
		}
		return nil
	}); err != nil {
		return err
	}
	if ok {
		r.linked = true
		return nil
	}
	m.event("warn", "Wrong code from the reset email")
	switch {
	case paused:
		m.event("warn", "Reset links and codes paused for a day after 10 wrong codes")
		return &CodesPausedError{now.Add(CodePause)}
	case left <= 0:
		return ErrCodeSpent
	}
	return &WrongCodeError{Left: left}
}

// Linked says the link or its code was accepted.
func (r *Recovery) Linked() bool { return r.linked && r.vk != nil }

// Email is the address the reset link goes to.
func (r *Recovery) Email() (string, error) {
	rec, err := r.m.load()
	if err != nil {
		return "", err
	}
	return rec.Email, nil
}

// ---- the mail account that sends reset links ----

func mailAAD(id string) []byte { return []byte("rc-mail-v1\x00" + id) }

func (m *Manager) mailKey() []byte { return secure.Derive(m.ds, nil, "rc/account/mail/v1") }

// MailAccount returns the saved mail account (as given to SetMailAccount), or nil when none is set
// up. It is readable while signed out, because a reset needs it.
func (m *Manager) MailAccount() ([]byte, error) {
	rec, err := m.load()
	if err != nil {
		return nil, err
	}
	if rec.Mail == nil {
		return nil, nil
	}
	k := m.mailKey()
	defer secure.Wipe(k)
	b, err := secure.Open(k, rec.Mail.Nonce, rec.Mail.Box, mailAAD(rec.ID))
	if err != nil {
		return nil, store.ErrTampered
	}
	return b, nil
}

// MailPassword reads the mail account's password from the OS keyring.
func (m *Manager) MailPassword() (string, error) {
	b, err := m.kr.Get(itemMailPassword)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", errors.New("The mail password isn't in the keyring any more. Type it again in Settings › Account.")
	}
	if err != nil {
		return "", fmt.Errorf("the OS keyring can't be read: %w", err)
	}
	return string(b), nil
}

// SetMailAccount saves the mail account that sends reset links: its settings encrypted in the sealed
// record, its password in the OS keyring (outside the vault, so a link can be sent while signed
// out). It needs the open vault and the app password. An empty mailPassword keeps the saved one.
func (m *Manager) SetMailAccount(v *vault.Vault, password string, cfg []byte, mailPassword string) error {
	if _, err := m.vaultOpen(v); err != nil {
		return err
	}
	rec, err := m.load()
	if err != nil {
		return err
	}
	mp, err := m.checkPw(rec, password)
	if err != nil {
		return err
	}
	secure.Wipe(mp)
	if mailPassword == "" {
		if _, err := m.kr.Get(itemMailPassword); err != nil {
			return fieldErr("mail_password", "Type the mail account's password.")
		}
	} else if err := m.kr.Set(itemMailPassword, []byte(mailPassword)); err != nil {
		return fmt.Errorf("the OS keyring can't be written: %w", err)
	}
	k := m.mailKey()
	defer secure.Wipe(k)
	err = m.update(func(x *Record) error {
		n, b := secure.Seal(k, cfg, mailAAD(x.ID))
		x.Mail = &Wrap{Nonce: n, Box: b}
		x.MailTested = 0
		return nil
	})
	if err == nil {
		m.event("info", "Mail account for reset links saved")
	}
	return err
}

// MarkMailTested records that a test email went out.
func (m *Manager) MarkMailTested(v *vault.Vault) error {
	if _, err := m.vaultOpen(v); err != nil {
		return err
	}
	now := m.now()
	return m.update(func(x *Record) error { x.MailTested = now.UnixMilli(); return nil })
}

// vaultOpen proves the vault is open (Settings changes need it).
func (m *Manager) vaultOpen(v *vault.Vault) (bool, error) {
	if v == nil {
		return false, vault.ErrClosed
	}
	k, err := v.Key()
	if err != nil {
		return false, err
	}
	secure.Wipe(k)
	return true, nil
}
