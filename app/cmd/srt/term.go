package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// console reads answers from the terminal and writes prompts and messages to stderr, so stdout
// carries only data (lists, logs).
type console struct {
	in    *bufio.Reader
	tty   bool
	out   io.Writer
	color bool
}

var con = &console{
	in:    bufio.NewReader(os.Stdin),
	tty:   term.IsTerminal(int(os.Stdin.Fd())),
	out:   os.Stderr,
	color: term.IsTerminal(int(os.Stderr.Fd())) && os.Getenv("NO_COLOR") == "",
}

// errStop: the person ended the input (Ctrl-D).
var errStop = errors.New("stopped")

func (c *console) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }
func (c *console) println(a ...any)               { fmt.Fprintln(c.out, a...) }

func (c *console) style(code, s string) string {
	if !c.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (c *console) good(s string) string  { return c.style("32", s) }
func (c *console) bad(s string) string   { return c.style("31", s) }
func (c *console) warn(s string) string  { return c.style("33", s) }
func (c *console) dim(s string) string   { return c.style("2", s) }
func (c *console) bold(s string) string  { return c.style("1", s) }
func (c *console) title(s string) string { return c.style("1;35", s) }

// line reads one line. On a terminal it is shown as typed.
func (c *console) line(prompt string) (string, error) {
	c.printf("%s", prompt)
	s, err := c.in.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) && s == "" {
			c.println()
			return "", errStop
		}
		if !errors.Is(err, io.EOF) {
			return "", err
		}
	}
	return strings.TrimRight(s, "\r\n"), nil
}

// lineOr reads a line, giving def when it is left empty.
func (c *console) lineOr(prompt, def string) (string, error) {
	if def != "" {
		prompt = fmt.Sprintf("%s %s ", strings.TrimSuffix(prompt, " "), c.dim("["+def+"]"))
	}
	s, err := c.line(prompt)
	if err != nil {
		return "", err
	}
	if s = strings.TrimSpace(s); s == "" {
		return def, nil
	}
	return s, nil
}

// optionalOr reads a line for a field that may be empty: empty keeps def, "-" leaves it empty.
func (c *console) optionalOr(prompt, def string) (string, error) {
	if def != "" {
		prompt = fmt.Sprintf("%s %s ", strings.TrimSuffix(prompt, " "), c.dim("["+def+", - for none]"))
	}
	s, err := c.line(prompt)
	if err != nil {
		return "", err
	}
	switch s = strings.TrimSpace(s); s {
	case "":
		return def, nil
	case "-":
		return "", nil
	}
	return s, nil
}

// secret reads without echo on a terminal. Ctrl-C puts the terminal back before the program ends.
func (c *console) secret(prompt string) (string, error) {
	c.printf("%s", prompt)
	if !c.tty {
		s, err := c.in.ReadString('\n')
		if err != nil && (s == "" || !errors.Is(err, io.EOF)) {
			if errors.Is(err, io.EOF) {
				return "", errStop
			}
			return "", err
		}
		return strings.TrimRight(s, "\r\n"), nil
	}
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	done := make(chan struct{})
	go func() {
		select {
		case <-sig:
			term.Restore(fd, state)
			c.println()
			os.Exit(130)
		case <-done:
		}
	}()
	b, err := term.ReadPassword(fd)
	close(done)
	signal.Stop(sig)
	c.println()
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// yes asks a yes/no question.
func (c *console) yes(prompt string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	for {
		s, err := c.line(prompt + " " + c.dim(hint) + " ")
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		c.println("  Type y or n.")
	}
}

// number asks for a whole number from lo to hi; empty gives def.
func (c *console) number(prompt string, lo, hi, def int) (int, error) {
	for {
		d := ""
		if def >= lo {
			d = strconv.Itoa(def)
		}
		s, err := c.lineOr(prompt, d)
		if err != nil {
			return 0, err
		}
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err == nil && n >= lo && n <= hi {
			return n, nil
		}
		c.printf("  %s\n", c.warn(fmt.Sprintf("Type a number from %d to %d.", lo, hi)))
	}
}

// pin reads a 6-digit PIN without echo; a typo in the length isn't sent (and costs no try).
func (c *console) pin(prompt string) (string, error) {
	for {
		p, err := c.secret(prompt)
		if err != nil {
			return "", err
		}
		p = strings.TrimSpace(p)
		if len(p) == 6 && strings.Trim(p, "0123456789") == "" {
			return p, nil
		}
		c.printf("  %s\n", c.warn("Use 6 digits."))
	}
}

// fail prints an error with its fix.
func (c *console) fail(msg, hint string) {
	c.printf("%s %s\n", c.bad("✗"), msg)
	if hint != "" {
		c.printf("  %s\n", c.dim(hint))
	}
}
