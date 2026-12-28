package vpn

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Bundle reads an OpenVPN file and makes it whole: each file it names (ca, cert, key, tls-auth,
// tls-crypt, pkcs12 …) goes inside it as an inline block, so it can be kept in the vault and started
// on any computer, Ubuntu or Windows, without the files beside it. Options that run programs or that
// the app sets itself (scripts, plugins, management, logs) are left out; auth-user-pass loses its
// file, since each server's own VPN login comes from the vault. dropped names what was left out.
func Bundle(file string) (config string, dropped []string, err error) {
	data, err := readSmall(file)
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Dir(file)
	var out strings.Builder
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	block := ""
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		t := strings.TrimSpace(line)
		if block != "" { // inside <ca>…</ca>: copied as it is
			out.WriteString(line + "\n")
			if strings.EqualFold(t, "</"+block+">") {
				block = ""
			}
			continue
		}
		if strings.HasPrefix(t, "<") && strings.HasSuffix(t, ">") && !strings.HasPrefix(t, "</") {
			block = strings.ToLower(strings.Trim(t, "<>"))
			out.WriteString(line + "\n")
			continue
		}
		if t == "" || t[0] == '#' || t[0] == ';' {
			out.WriteString(line + "\n")
			continue
		}
		args := splitArgs(t)
		opt := strings.ToLower(strings.TrimPrefix(args[0], "--"))
		switch {
		case droppedOpt[opt] || strings.HasPrefix(opt, "management"):
			dropped = append(dropped, opt)
			continue
		case opt == "auth-user-pass":
			out.WriteString("auth-user-pass\n")
			continue
		case inlineOpt[opt] && len(args) > 1 && args[1] != "[inline]":
			if opt == "crl-verify" && len(args) > 2 && strings.EqualFold(args[2], "dir") {
				return "", nil, &Error{Msg: "The file checks certificates against a folder (crl-verify … dir).",
					Hint: "Ask for a file with the list inline, or one crl.pem file."}
			}
			p := args[1]
			if !filepath.IsAbs(p) {
				p = filepath.Join(dir, p)
			}
			b, err := readSmall(p)
			if err != nil {
				return "", nil, &Error{Msg: fmt.Sprintf("The file uses %s, which can't be read: %v", args[1], err),
					Hint: "Keep the files it names in the same folder as the .ovpn file, then import it again.", Err: err}
			}
			body := string(b)
			if opt == "pkcs12" {
				body = base64.StdEncoding.EncodeToString(b)
			}
			if (opt == "tls-auth" || opt == "secret") && len(args) > 2 {
				out.WriteString("key-direction " + args[2] + "\n")
			}
			out.WriteString("<" + opt + ">\n" + strings.TrimRight(body, "\r\n") + "\n</" + opt + ">\n")
			continue
		}
		out.WriteString(line + "\n")
	}
	if err := sc.Err(); err != nil {
		return "", nil, &Error{Msg: "Couldn't read the file: " + err.Error(), Err: err}
	}
	if block != "" {
		return "", nil, &Error{Msg: fmt.Sprintf("The file ends inside <%s>: it is cut short.", block),
			Hint: "Download the .ovpn file again."}
	}
	return out.String(), dropped, nil
}

// options whose file goes inside as a block
var inlineOpt = map[string]bool{"ca": true, "cert": true, "key": true, "extra-certs": true, "pkcs12": true,
	"tls-auth": true, "tls-crypt": true, "tls-crypt-v2": true, "secret": true, "crl-verify": true}

// options left out: they run programs, or the app sets them itself
var droppedOpt = map[string]bool{"up": true, "down": true, "route-up": true, "route-pre-down": true,
	"ipchange": true, "tls-verify": true, "auth-user-pass-verify": true, "client-connect": true,
	"client-disconnect": true, "learn-address": true, "plugin": true, "script-security": true,
	"log": true, "log-append": true, "daemon": true, "cd": true, "config": true, "writepid": true,
	"status": true, "syslog": true, "service": true, "chroot": true, "remap-usr1": true,
	"auth-retry": true}

func readSmall(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > 1<<20 {
		return nil, fmt.Errorf("%s is over 1 MB: not an OpenVPN file", filepath.Base(p))
	}
	b := make([]byte, st.Size())
	_, err = io.ReadFull(f, b)
	return b, err
}

// splitArgs splits an option line as OpenVPN does: spaces between words, quotes keep one word.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	q := rune(0)
	have := false
	for _, r := range s {
		switch {
		case q != 0 && r == q:
			q = 0
		case q == 0 && (r == '"' || r == '\''):
			q, have = r, true
		case q == 0 && (r == ' ' || r == '\t'):
			if have {
				out = append(out, cur.String())
				cur.Reset()
				have = false
			}
		default:
			cur.WriteRune(r)
			have = true
		}
	}
	if have {
		out = append(out, cur.String())
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}
