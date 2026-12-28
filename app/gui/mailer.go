//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"time"

	"srtstudio/internal/account"
	"srtstudio/internal/mail"
)

// The two emails the app sends, both to the account's own address from the mail account saved in
// Settings: the reset link (with its 6-digit code) and a test.

func mailAccount(acct *account.Manager) (mail.Config, string, error) {
	var cfg mail.Config
	b, err := acct.MailAccount()
	if err != nil {
		return cfg, "", err
	}
	if b == nil {
		return cfg, "", account.ErrNoMailAccount
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, "", fmt.Errorf("the saved mail account can't be read: %w", err)
	}
	pw, err := acct.MailPassword()
	return cfg, pw, err
}

func send(ctx context.Context, acct *account.Manager, m mail.Message) error {
	cfg, pw, err := mailAccount(acct)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return mail.Send(ctx, cfg, pw, m)
}

// mailHint is what to do about a failed send.
func mailHint(err error) string {
	var me *mail.Error
	if errors.As(err, &me) {
		return me.Hint
	}
	return ""
}

func computerName() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "this computer"
}

func resetEmail(to string, l *account.Link) mail.Message {
	host := computerName()
	until := l.Expires.Local().Format("15:04 on Mon 2 Jan")
	code := l.Code[:3] + " " + l.Code[3:]
	text := fmt.Sprintf(`Hello,

Someone asked to reset the SRT Studio password on %s. If it was you, open this link on that computer. It opens a private page in the app:

%s

If the link doesn't open the app, type this code on its "Check your email" page:

    %s

The link and the code work once, until %s (15 minutes).

If it wasn't you, don't use the link. Someone has your security answers or your recovery code, and the use of that computer. Once you are signed in, print a new recovery code and change your security questions in Settings > Account.

SRT Studio
`, host, l.URL(), code, until)
	h := html.EscapeString
	body := fmt.Sprintf(`<!DOCTYPE html><html><body style="margin:0;padding:24px;background:#F8F7FC;font-family:Ubuntu,'Segoe UI',Arial,sans-serif;color:#2B2839">
<div style="max-width:520px;margin:0 auto;background:#fff;border:1px solid #E4E0EE;border-radius:14px;padding:26px 28px">
<p style="margin:0 0 14px;font-weight:700;color:#5341C0">SRT Studio</p>
<h1 style="font-size:20px;margin:0 0 10px">Reset your password</h1>
<p style="margin:0 0 16px;line-height:1.5">Someone asked to reset the SRT Studio password on <b>%s</b>. If it was you, open this link on that computer. It opens a private page in the app.</p>
<p style="margin:0 0 18px"><a href="%s" style="display:inline-block;background:#D9D2FC;color:#2E2475;font-weight:700;text-decoration:none;padding:11px 18px;border-radius:9px">Open the reset page</a></p>
<p style="margin:0 0 6px;color:#676279;font-size:13px">If the link doesn't open the app, type this code on its "Check your email" page:</p>
<p style="margin:0 0 18px;font:700 26px/1.2 'Ubuntu Mono',Consolas,monospace;letter-spacing:4px">%s</p>
<p style="margin:0 0 14px;color:#676279;font-size:13px;line-height:1.5">The link and the code work once, until %s (15 minutes).</p>
<p style="margin:0;color:#676279;font-size:13px;line-height:1.5">If it wasn't you, don't use the link. Someone has your security answers or your recovery code, and the use of that computer. Once you are signed in, print a new recovery code and change your security questions in Settings › Account.</p>
</div></body></html>`, h(host), h(l.URL()), h(code), h(until))
	return mail.Message{To: to, Subject: "Your SRT Studio reset link", Text: text, HTML: body}
}

func sendResetEmail(ctx context.Context, acct *account.Manager, to string, l *account.Link) error {
	return send(ctx, acct, resetEmail(to, l))
}

func sendTestEmail(ctx context.Context, acct *account.Manager, to string) error {
	text := fmt.Sprintf(`Hello,

This is a test from SRT Studio on %s. It went out through the mail account saved in Settings > Account, so reset links will reach you here.

Nothing else to do.

SRT Studio
`, computerName())
	return send(ctx, acct, mail.Message{To: to, Subject: "SRT Studio: test email", Text: text})
}
