package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"io"
	"strings"
	"testing"

	"srtstudio/internal/servers"
)

// quietConsole answers prompts from in and keeps what is written.
func quietConsole(t *testing.T, in string) *bytes.Buffer {
	old := *con
	t.Cleanup(func() { *con = old })
	out := &bytes.Buffer{}
	*con = console{in: bufio.NewReader(strings.NewReader(in)), out: out}
	return out
}

func TestRouteFlag(t *testing.T) {
	route, rest, err := routeFlag([]string{"-office", "web", "1"})
	if err != nil || route != servers.RouteDirect || strings.Join(rest, " ") != "web 1" {
		t.Fatal(route, rest, err)
	}
	if route, rest, _ = routeFlag([]string{"--away", "away", "-away"}); route != servers.RouteVPN || strings.Join(rest, " ") != "away" {
		t.Fatal(route, rest)
	}
	if _, _, err = routeFlag([]string{"-office", "web", "-away"}); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatal(err)
	}
}

func TestRouteNote(t *testing.T) {
	always := servers.Server{Name: "db", VPN: "v1"}
	none := servers.Server{Name: "lab"}
	ask := servers.Server{Name: "web", VPN: "v1", AskRoute: true}
	if n := routeNote(always, servers.RouteDirect); !strings.Contains(n, "always goes through its VPN: -office") {
		t.Fatal(n)
	}
	if n := routeNote(none, servers.RouteVPN); !strings.Contains(n, "has no VPN: -away") {
		t.Fatal(n)
	}
	if n := routeNote(ask, servers.RouteDirect); n != "" {
		t.Fatal(n)
	}
}

func TestPlainDropsControlCharacters(t *testing.T) {
	in := "Deleted 2 items in /srv/\x1b]52;c;aGk=\x07x\x1b[2J\tok\r\nnext \u009b31m"
	if got := plain(in); got != "Deleted 2 items in /srv/]52;c;aGk=x[2J\tok  next 31m" {
		t.Fatalf("%q", got)
	}
}

func TestParseFlags(t *testing.T) {
	quietConsole(t, "")
	mk := func() (*flag.FlagSet, *int) {
		fs := flag.NewFlagSet("logs", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		return fs, fs.Int("n", 50, "how many lines")
	}
	fs, n := mk()
	if err := parseFlags(fs, []string{"-n", "5"}); err != nil || *n != 5 {
		t.Fatal(err, *n)
	}
	fs, _ = mk()
	if err := parseFlags(fs, []string{"-h"}); !errors.Is(err, flag.ErrHelp) || report(err) != 0 {
		t.Fatal("help:", err)
	}
	fs, _ = mk()
	var ue *userError
	if err := parseFlags(fs, []string{"-n", "abc"}); !errors.As(err, &ue) || ue.msg != "" || report(err) != 1 {
		t.Fatal("a wrong value:", err)
	}
	fs, _ = mk()
	if err := parseFlags(fs, []string{"web1"}); !errors.As(err, &ue) || !strings.Contains(ue.msg, `doesn't take "web1"`) {
		t.Fatal("a word:", err)
	}
}

func TestOptionalOr(t *testing.T) {
	quietConsole(t, "\n-\n10.0.0.9\n")
	for _, want := range []string{"10.0.0.5", "", "10.0.0.9"} {
		if got, err := con.optionalOr("  IP:", "10.0.0.5"); err != nil || got != want {
			t.Fatalf("got %q, want %q (%v)", got, want, err)
		}
	}
}
