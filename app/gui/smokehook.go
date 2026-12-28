//go:build desktop && smoketest

package main

// The smoke test's hook (tools/gui-smoke). This file is built only with the smoketest tag, into a
// separate test program; the app itself never contains it.
//
// The test sends one JSON line per step, {"js": "…"}, over the unix socket named by
// SRT_SMOKE_SOCK. The page runs the script as the body of an async function and the hook
// answers with one line: {"ok": true, "v": result} or {"ok": false, "e": "error"}.
// {"go": "mem"} answers with the Go runtime's memory figures instead; {"go": "free"} first returns
// what it can to the OS (debug.FreeOSMemory).
// SRT_SMOKE_IDLE_UNIT_MS shortens the idle lock's minute, so the test needn't wait 5 minutes.

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	goruntime "runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"srtstudio/internal/servers"
)

func init() {
	if ms, err := strconv.Atoi(os.Getenv("SRT_SMOKE_IDLE_UNIT_MS")); err == nil && ms > 0 {
		idleUnit = time.Duration(ms) * time.Millisecond
	}
	smokeStart = startSmoke
	displayIdle, displayFirst = 2*time.Second, 20*time.Second
}

var (
	smokeMu   sync.Mutex
	smokeWait = map[string]chan string{}
)

// SmokeResult is how the page answers the test (smoketest builds only).
func (a *App) SmokeResult(id, v string) {
	smokeMu.Lock()
	ch := smokeWait[id]
	smokeMu.Unlock()
	if ch != nil {
		select {
		case ch <- v:
		default:
		}
	}
}

func startSmoke(a *App, ctx context.Context) {
	path := os.Getenv("SRT_SMOKE_SOCK")
	if path == "" {
		return
	}
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		os.Stderr.WriteString("smoke: " + err.Error() + "\n")
		return
	}
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go smokeConn(ctx, c)
		}
	}()
}

func smokeConn(ctx context.Context, c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var req struct {
			JS      string `json:"js"`
			Timeout int    `json:"timeout"` // seconds; 30 if 0
			Go      string `json:"go"`      // "mem" or "free"
		}
		out := `{"ok":false,"e":"bad request"}`
		if json.Unmarshal(sc.Bytes(), &req) == nil {
			if req.Go != "" {
				out = smokeMem(req.Go == "free")
			} else {
				out = smokeRun(ctx, req.JS, req.Timeout)
			}
		}
		if _, err := c.Write([]byte(out + "\n")); err != nil {
			return
		}
	}
}

func smokeRun(ctx context.Context, js string, timeout int) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	ch := make(chan string, 1)
	smokeMu.Lock()
	smokeWait[id] = ch
	smokeMu.Unlock()
	defer func() {
		smokeMu.Lock()
		delete(smokeWait, id)
		smokeMu.Unlock()
	}()
	idJS, _ := json.Marshal(id)
	runtime.WindowExecJS(ctx, `(async () => {
  let out;
  try {
    const r = await (async () => {
`+js+`
    })();
    out = JSON.stringify({ ok: true, v: r === undefined ? null : r });
  } catch (e) {
    out = JSON.stringify({ ok: false, e: String((e && e.stack) || e) });
  }
  window.go.main.App.SmokeResult(`+string(idJS)+`, out);
})();`)
	if timeout <= 0 {
		timeout = 30
	}
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Duration(timeout) * time.Second):
		return `{"ok":false,"e":"no answer from the page"}`
	case <-ctx.Done():
		return `{"ok":false,"e":"the window closed"}`
	}
}

// smokeMem reports the Go side's memory in KiB.
func smokeMem(free bool) string {
	if free {
		debug.FreeOSMemory()
	}
	var m goruntime.MemStats
	goruntime.ReadMemStats(&m)
	k := func(v uint64) uint64 { return v / 1024 }
	b, _ := json.Marshal(map[string]any{"ok": true, "v": map[string]uint64{
		"heapAlloc": k(m.HeapAlloc), "heapInuse": k(m.HeapInuse), "heapIdle": k(m.HeapIdle),
		"heapReleased": k(m.HeapReleased), "stack": k(m.StackInuse), "sys": k(m.Sys), "gc": uint64(m.NumGC),
	}})
	return string(b)
}

// SmokeVPN saves a stand-in OpenVPN profile (smoketest builds only): this container has no
// NetworkManager to import one, and the test needs a profile for a server that asks office or away.
// Starting it fails, at the VPN step, which is what the test checks for Away.
func (a *App) SmokeVPN(name string) (string, error) {
	s, err := a.unlocked()
	if err != nil {
		return "", err
	}
	return s.Book.SaveVPN("", servers.VPNProfile{Name: name, Kind: servers.VPNOpenVPN, NMUUID: "00000000-0000-4000-8000-00000000smoke",
		Config: "client\nremote 192.0.2.1 1194\n"})
}

// SmokeDropIdle closes a server's unused pooled connection at once (smoketest builds only), so the
// next tab connects, and asks, again instead of reusing it.
func (a *App) SmokeDropIdle(name string) (bool, error) {
	s, err := a.unlocked()
	if err != nil {
		return false, err
	}
	it, err := s.Book.Find(name)
	if err != nil {
		return false, err
	}
	return a.pool.CloseIdle(it.ID), nil
}
