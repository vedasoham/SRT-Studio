package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"srtstudio/internal/account"
	"srtstudio/internal/core"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
)

// parseFlags reads a command's flags. The flag package has printed its own message for a wrong
// flag (and the help for -h), so the error says nothing more. Words that aren't flags are refused.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return &userError{}
	}
	if fs.NArg() > 0 {
		return &userError{fmt.Sprintf("srt %s doesn't take %q.", fs.Name(), fs.Arg(0)), "srt " + fs.Name() + " -h lists what it takes."}
	}
	return nil
}

// plain is text from the log for the terminal: tabs stay, other control characters (escape
// sequences that a server's folder name or a VPN tool's line could carry) are left out.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return r
		case r == '\n' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

func cmdLogs(s *core.Session, args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	n := fs.Int("n", 50, "how many lines")
	errorsOnly := fs.Bool("errors", false, "errors only")
	server := fs.String("server", "", "one server")
	raw := fs.Bool("raw", false, "show the tools' own lines too")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *n < 1 {
		return &userError{"-n is how many lines: 1 or more.", "srt logs -n 50"}
	}
	if *server != "" {
		it, err := s.Book.Find(*server)
		if err != nil {
			return notFound(err)
		}
		*server = it.Value.Name
	}
	rows, err := s.DB.Logs(store.LogQuery{Server: *server, ErrorsOnly: *errorsOnly, Limit: *n})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		con.println("No log lines.")
		return nil
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		lvl := fmt.Sprintf("%-5s", r.Level)
		switch r.Level {
		case "error":
			lvl = con.bad(lvl)
		case "warn":
			lvl = con.warn(lvl)
		}
		if r.Unreadable {
			fmt.Printf("%s  %s  %-7s  %-12s  %s\n", time.UnixMilli(r.TS).Format("2006-01-02 15:04:05"), lvl, r.Source, "?",
				con.dim("(can't be read: changed outside the app, or written on another computer)"))
			continue
		}
		fmt.Printf("%s  %s  %-7s  %-12s  %s\n", time.UnixMilli(r.TS).Format("2006-01-02 15:04:05"), lvl, r.Source, plain(r.Server), plain(r.Message))
		if *raw && r.Raw != "" {
			for _, l := range strings.Split(r.Raw, "\n") {
				fmt.Printf("    %s\n", con.dim(plain(l)))
			}
		}
	}
	con.printf("%s\n", con.dim(fmt.Sprintf("Passwords and codes are masked. Logs are kept %d days.", 30)))
	return nil
}

func cmdUsage(s *core.Session, args []string) error {
	fs := flag.NewFlagSet("usage", flag.ContinueOnError)
	days := fs.Int("days", 7, "how many days back")
	server := fs.String("server", "", "one server")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *days < 1 {
		return &userError{"-days is how many days back: 1 or more.", "srt usage -days 7"}
	}
	names := map[string]string{}
	all, err := s.Book.Servers()
	if err != nil {
		return err
	}
	for _, it := range all {
		names[it.ID] = it.Value.Name
	}
	id := ""
	if *server != "" {
		it, err := s.Book.Find(*server)
		if err != nil {
			return notFound(err)
		}
		id = it.ID
	}
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 1-*days)
	rows, err := s.DB.Usage(id, from.UnixMilli(), now.Add(time.Minute).UnixMilli())
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		con.printf("No sessions in the last %d days.\n", *days)
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "LOGGED IN\tENDED\tUSED\tSERVER\tWHY IT ENDED")
	total := map[string]int64{}
	for _, r := range rows {
		end, why := "open", r.Reason
		if r.Ended > 0 {
			end = time.UnixMilli(r.Ended).Format("15:04")
		}
		name := names[r.Server]
		if name == "" {
			name = "(deleted)"
		}
		total[name] += r.Used
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", time.UnixMilli(r.Started).Format("Mon Jan 2 15:04"), end,
			minutes(time.Duration(r.Used)*time.Second), name, why)
	}
	w.Flush()
	keys := make([]string, 0, len(total))
	for k := range total {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return total[keys[i]] > total[keys[j]] })
	con.printf("\nUsed in the last %d days:", *days)
	for _, k := range keys {
		con.printf("  %s %s", k, minutes(time.Duration(total[k])*time.Second))
	}
	con.println()
	return nil
}

func cmdStatus(s *core.Session) error {
	in, err := s.Acct.Info()
	if err != nil {
		return err
	}
	all, _ := s.Book.Servers()
	vpns, _ := s.Book.VPNs()
	day := "Mon, Jan 2 15:04"
	fmt.Printf("Account      %s (%s)\n", in.Email, in.User)
	fmt.Printf("Signed in    until %s · the password is asked every %d days\n", in.SignedInUntil.Format(day), in.SignInDays)
	fmt.Printf("PIN          set %s · a new one is due %s\n", in.PINSet.Format("Jan 2"), in.PINDueAt.Format("Mon, Jan 2"))
	fmt.Printf("Recovery     code printed %s · questions: %s / %s\n", in.CodeMade.Format("Jan 2"), in.Questions[0], in.Questions[1])
	fmt.Printf("Data         %s, %s · %s (sealed)\n", plural(len(all), "server", "servers"),
		plural(len(vpns), "VPN profile", "VPN profiles"), s.DB.Path())
	return nil
}

// cmdCheck checks the data file's seal without opening the vault. -accept takes an older or
// different copy after the password (a crash, or a back-up you put back yourself).
func cmdCheck(app *core.App, args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	accept := fs.Bool("accept", false, "accept the data file as it is (asks for the password)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	gate, err := app.Acct.Start()
	if err == nil {
		if gate == account.GateSignUp {
			con.println("No account yet: the data file is empty.")
			return nil
		}
		con.printf("%s The data file's seal is intact, and it is the copy this computer last saved.\n", con.good("✓"))
		con.printf("  %s\n", con.dim(app.DB.Path()))
		return nil
	}
	if !*accept || !errors.Is(err, store.ErrRolledBack) {
		return startError(app, err)
	}
	con.println("The data file is intact but isn't the copy this computer last saved.")
	con.println("Accept it only if you put it back yourself, or after a crash or power cut.")
	email, err := con.line("Email: ")
	if err != nil {
		return err
	}
	pw, err := con.secret("Password: ")
	if err != nil {
		return err
	}
	if err := app.Acct.AcceptCopy(email, pw); err != nil {
		var wp *account.WrongPasswordError
		if errors.As(err, &wp) {
			return &userError{"That email and password don't match. Nothing was changed.", ""}
		}
		return startError(app, err)
	}
	con.printf("%s Accepted. Open SRT Studio as usual.\n", con.good("✓"))
	return nil
}

func cmdPIN(s *core.Session) error {
	if in, err := s.Acct.Info(); err == nil {
		// a PIN changes at most once a day, unless it is due: say so before asking for it
		now, until := time.Now(), in.PINSet.Add(account.MinPINAge)
		if now.Before(in.PINDueAt) && !now.Before(in.PINSet) && now.Before(until) {
			return &userError{(&account.PINTooSoonError{Until: until}).Error(), ""}
		}
	}
	con.println("Change your PIN. Not one of your last 3, and not a simple pattern like 123456 or 111111.")
	cur, err := con.pin("Current PIN: ")
	if err != nil {
		return err
	}
	for {
		p, err := newPINLoop(account.CheckPIN)
		if err != nil {
			return err
		}
		err = s.Acct.ChangePIN(s.Vault, cur, p)
		var wp *account.WrongPINError
		switch {
		case errors.As(err, &wp):
			return &userError{wp.Error(), ""}
		case errors.Is(err, account.ErrSignInEnded):
			return &userError{err.Error(), ""}
		case errors.As(err, new(*account.PINTooSoonError)):
			return &userError{err.Error(), ""}
		case errors.Is(err, account.ErrPINUsedBefore):
			con.printf("  %s\n", con.warn(err.Error()))
			continue
		case err != nil:
			return err
		}
		con.printf("%s New PIN set. It lasts 30 days, until %s.\n", con.good("✓"), time.Now().Add(account.PINLifetime).Format("Mon, Jan 2"))
		return nil
	}
}

func cmdCode(s *core.Session) error {
	con.println("Print a new recovery code. Your current code keeps working until you finish here.")
	pw, err := con.secret("Password: ")
	if err != nil {
		return err
	}
	cc, err := s.Acct.NewCode(s.Vault, pw)
	if err != nil {
		return &userError{err.Error(), ""}
	}
	in, _ := s.Acct.Info()
	code, _ := secure.NormalizeCode(cc.Code())
	if err := showCode(code, in.Email); err != nil {
		return err
	}
	if err := cc.Confirm(code[len(code)-4:]); err != nil {
		return err
	}
	con.printf("%s New recovery code saved. The old one no longer works.\n", con.good("✓"))
	return nil
}

func cmdSignOut(app *core.App) error {
	if _, err := app.Acct.Start(); err != nil {
		return startError(app, err)
	}
	if err := app.Acct.SignOut(); err != nil {
		return err
	}
	con.printf("%s Signed out. Your email and password are asked next time.\n", con.good("✓"))
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
