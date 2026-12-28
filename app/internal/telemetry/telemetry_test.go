package telemetry

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// ---- the parser, on fixed output ----

// gnuDF is df -kPT as GNU df prints it (busybox -T prints the same columns).
const gnuDF = `Filesystem     Type     1024-blocks      Used Available Capacity Mounted on
udev           devtmpfs     4000000         0   4000000       0% /dev
tmpfs          tmpfs         800000      1500    798500       1% /run
/dev/sda2      ext4       100000000  40000000  55000000      43% /
/dev/loop0     squashfs       65000     65000         0     100% /snap/core20/1234
/dev/sda1      vfat          523248      6000    517248       2% /boot/efi
/dev/sdb1      xfs        500000000 100000000 400000000      20% /data
/dev/sda2      ext4       100000000  40000000  55000000      43% /srv/www
/dev/sdc1      ext4        20000000   1000000  19000000       5% /mnt/my disk
/dev/nvme0n1p1 btrfs      200000000  50000000 150000000      25% /home
overlay        overlay    100000000  40000000  55000000      43% /var/lib/docker/overlay2/abc/merged
efivarfs       efivarfs         246       168        74      70% /sys/firmware/efi/efivars
srv:/export    nfs4       900000000 100000000 800000000      12% /mnt/nfs
/dev/sdd1      ext4               -         -         -       -  /mnt/odd
`

// gnuDisks is what gnuDF gives: no pseudo, image or network file systems, /dev/sda2 once (at /),
// largest first, 4 of the 5 real ones.
var gnuDisks = []Disk{
	{"/data", 500000000 * 1024, 100000000 * 1024},
	{"/home", 200000000 * 1024, 50000000 * 1024},
	{"/", 100000000 * 1024, 40000000 * 1024},
	{"/mnt/my disk", 20000000 * 1024, 1000000 * 1024},
}

// block1 and block2 are two blocks of the watch script, as a server prints them 2 s apart (with a
// login script's greeting first).
const block1 = `Welcome to web-1!
@@rc:begin
@@rc:stat
cpu  1000 0 500 8000 500 0 0 0 0 0
@@rc:cpus
4
@@rc:mem
MemTotal:        8000000 kB
MemFree:         1000000 kB
MemAvailable:    6000000 kB
Buffers:          200000 kB
Cached:          3000000 kB
SwapTotal:       2000000 kB
SwapFree:        1500000 kB
@@rc:load
0.52 0.58 0.59 1/389 12345
@@rc:uptime
350735.47 1398487.18
@@rc:net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:   50000     500    0    0    0     0          0         0    50000     500    0    0    0     0       0          0
  eth0: 1000000    1000    0    0    0     0          0         0   500000     800    0    0    0     0       0          0
 wlan0:       0       0    0    0    0     0          0         0        0       0    0    0    0     0       0          0
veth1a2:    7000      10    0    0    0     0          0         0     9000      12    0    0    0     0       0          0
@@rc:df
` + gnuDF + `@@rc:users
3
@@rc:end
`

// block2: 400 of 1000 ticks busy; eth0 got 400000 and sent 100000 bytes, wlan0 got 2000; veth1a2 is
// gone and docker0 is new (both left out); eth0 is printed the old way, without a space after the colon.
const block2 = `@@rc:begin
@@rc:stat
cpu  1300 0 600 8500 600 0 0 0 0 0
@@rc:cpus
4
@@rc:mem
MemTotal:        8000000 kB
MemFree:          900000 kB
MemAvailable:    5000000 kB
Buffers:          200000 kB
Cached:          3000000 kB
SwapTotal:       2000000 kB
SwapFree:        1500000 kB
@@rc:load
1.00 0.75 0.50 2/400 12400
@@rc:uptime
350737.49 1398495.01
@@rc:net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:   90000     900    0    0    0     0          0         0    90000     900    0    0    0     0       0          0
  eth0:1400000    1400    0    0    0     0          0         0   600000     900    0    0    0     0       0          0
 wlan0:    2000       5    0    0    0     0          0         0        0       0    0    0    0     0       0          0
docker0:   5000      10    0    0    0     0          0         0     5000      10    0    0    0     0       0          0
@@rc:df
` + gnuDF + `@@rc:users
2
@@rc:end
`

// feedAll feeds text to d, all of it read at `at`, and returns the samples.
func feedAll(d *decoder, text string, at time.Time) ([]Sample, error) {
	var out []Sample
	sc := newScanner(strings.NewReader(text))
	for sc.Scan() {
		s, err := d.feed(sc.Text(), at)
		if err != nil {
			return out, err
		}
		if s != nil {
			out = append(out, *s)
		}
	}
	return out, sc.Err()
}

// one feeds text that holds exactly one block.
func one(t *testing.T, d *decoder, text string, at time.Time) Sample {
	t.Helper()
	got, err := feedAll(d, text, at)
	if err != nil || len(got) != 1 {
		t.Fatalf("%d samples, error %v", len(got), err)
	}
	checkSample(t, got[0])
	return got[0]
}

func TestTwoBlocks(t *testing.T) {
	var d decoder
	t0 := time.UnixMilli(1_700_000_000_000)
	s1 := one(t, &d, block1, t0)
	want1 := Sample{At: t0.UnixMilli(), CPU: -1, CPUs: 4, Load: [3]float64{0.52, 0.58, 0.59},
		MemTotal: 8000000 * 1024, MemUsed: 2000000 * 1024, SwapTotal: 2000000 * 1024, SwapUsed: 500000 * 1024,
		Disks: gnuDisks, RxRate: -1, TxRate: -1, Uptime: 350735, Users: 3}
	if !reflect.DeepEqual(s1, want1) {
		t.Fatalf("first sample\n got %+v\nwant %+v", s1, want1)
	}
	s2 := one(t, &d, block2, t0.Add(2*time.Second))
	want2 := Sample{At: t0.UnixMilli() + 2000, CPU: 40, CPUs: 4, Load: [3]float64{1, 0.75, 0.5},
		MemTotal: 8000000 * 1024, MemUsed: 3000000 * 1024, SwapTotal: 2000000 * 1024, SwapUsed: 500000 * 1024,
		Disks: gnuDisks, RxRate: 201000, TxRate: 50000, Uptime: 350737, Users: 2}
	if !reflect.DeepEqual(s2, want2) {
		t.Fatalf("second sample\n got %+v\nwant %+v", s2, want2)
	}

	// Counters that went back (a reset, a wrap) give "unknown", not a huge or negative number.
	block3 := strings.NewReplacer("cpu  1300 0 600 8500 600", "cpu  10 0 5 80 5", "eth0:1400000", "eth0:     10").Replace(block2)
	s3 := one(t, &d, block3, t0.Add(4*time.Second))
	if s3.CPU != -1 || s3.RxRate != -1 || s3.TxRate != 0 {
		t.Fatalf("after a reset: cpu %v rx %v tx %v", s3.CPU, s3.RxRate, s3.TxRate)
	}
	// and the block after that is fine again
	block4 := strings.NewReplacer("cpu  1300 0 600 8500 600", "cpu  60 0 5 120 15", "eth0:1400000", "eth0:   2010").Replace(block2)
	s4 := one(t, &d, block4, t0.Add(5*time.Second))
	if s4.CPU != 50 || s4.RxRate != 2000 {
		t.Fatalf("after the reset: cpu %v rx %v", s4.CPU, s4.RxRate)
	}
	// the same time twice: no rate
	s5 := one(t, &d, block4, t0.Add(5*time.Second))
	if s5.RxRate != -1 || s5.TxRate != -1 || s5.CPU != -1 {
		t.Fatalf("no time between blocks: cpu %v rx %v tx %v", s5.CPU, s5.RxRate, s5.TxRate)
	}
}

func TestOldKernelAndMissingParts(t *testing.T) {
	// No MemAvailable (before 3.14), no swap, no who, grep -c said 0 before nproc answered, an old
	// /proc/stat with only 4 numbers.
	const old = `@@rc:begin
@@rc:stat
cpu  100 0 100 800
@@rc:cpus
0
2
@@rc:mem
MemTotal:        1000000 kB
MemFree:          100000 kB
Buffers:           50000 kB
Cached:           250000 kB
SwapTotal:             0 kB
SwapFree:              0 kB
@@rc:load
0.00 0.01 0.05 1/80 999
@@rc:uptime
12.5 20.1
@@rc:net
@@rc:df
@@rc:users
@@rc:end
`
	var d decoder
	s := one(t, &d, old, time.Unix(100, 0))
	if s.MemTotal != 1000000*1024 || s.MemUsed != 600000*1024 || s.SwapTotal != 0 || s.SwapUsed != 0 {
		t.Fatalf("memory %d/%d swap %d/%d", s.MemUsed, s.MemTotal, s.SwapUsed, s.SwapTotal)
	}
	if s.CPUs != 2 || s.Users != -1 || s.Uptime != 12 || s.Disks == nil || len(s.Disks) != 0 {
		t.Fatalf("cpus %d users %d uptime %d disks %#v", s.CPUs, s.Users, s.Uptime, s.Disks)
	}
	s = one(t, &d, strings.Replace(old, "cpu  100 0 100 800", "cpu  150 0 150 900", 1), time.Unix(102, 0))
	if s.CPU != 50 {
		t.Fatalf("cpu %v", s.CPU)
	}
	if s.RxRate != -1 || s.TxRate != -1 { // no /proc/net/dev
		t.Fatalf("rates %v %v", s.RxRate, s.TxRate)
	}
	if b, _ := json.Marshal(s); !strings.Contains(string(b), `"disks":[]`) {
		t.Fatalf("no disks should be [] for the window: %s", b)
	}
}

func TestBusyboxDF(t *testing.T) {
	// Old busybox: df -kP has no Type column, so the device names tell.
	const df = `Filesystem           1024-blocks    Used Available Capacity Mounted on
/dev/root             30358348   4507284  24577228  15% /
devtmpfs                465472         0    465472   0% /dev
tmpfs                   498752         0    498752   0% /dev/shm
tmpfs                   199504      1032    198472   1% /run
/dev/mmcblk0p1          261108     51346    209762  20% /boot
shm                      65536         0     65536   0% /dev/shm
overlay               30358348   4507284  24577228  15% /var/lib/docker/overlay2/x/merged
nas:/volume1         999999999         1 999999998   1% /mnt/nas
//nas/share          999999999         1 999999998   1% /mnt/share
`
	want := []Disk{{"/", 30358348 * 1024, 4507284 * 1024}, {"/boot", 261108 * 1024, 51346 * 1024}}
	if got := disks(strings.Split(df, "\n")); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	// In a container / is an overlay: shown anyway when nothing else is left.
	const container = `Filesystem     Type    1024-blocks     Used Available Capacity Mounted on
overlay        overlay   960036896 691648456 258607144      73% /
tmpfs          tmpfs         65536         0     65536       0% /dev
shm            tmpfs         65536         0     65536       0% /dev/shm
`
	want = []Disk{{"/", 960036896 * 1024, 691648456 * 1024}}
	if got := disks(strings.Split(container, "\n")); !reflect.DeepEqual(got, want) {
		t.Fatalf("container: got %+v", got)
	}
}

func TestNotLinux(t *testing.T) {
	var d decoder
	_, err := feedAll(&d, "This is FreeBSD. Have fun!\n@@rc:noproc\n", time.Now())
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
	if err.Error() != "Telemetry needs a Linux server: this one has no /proc." {
		t.Fatalf("message %q", err)
	}
}

func TestBrokenBlocks(t *testing.T) {
	// A block cut short is dropped; an end without a begin is ignored; lines between blocks don't count.
	text := "@@rc:begin\n@@rc:stat\ncpu  1 2 3 4\n" + // cut short by the next begin
		block1 +
		"@@rc:end\n" + // no begin
		"more noise\n" + block2[:200] // cut short by the end of the output
	var d decoder
	got, err := feedAll(&d, text, time.Unix(5, 0))
	if err != nil || len(got) != 1 || got[0].CPUs != 4 || got[0].CPU != -1 {
		t.Fatalf("got %d samples (%v)", len(got), err)
	}
	if d.stray != "more noise" {
		t.Fatalf("stray %q", d.stray)
	}

	// A block too big to be ours is dropped, and the next one is read.
	big := "@@rc:begin\n@@rc:mem\n" + strings.Repeat("MemTotal: 1 kB\n", maxBlock/15+1) + "@@rc:end\n"
	d = decoder{}
	got, err = feedAll(&d, big+block1, time.Unix(5, 0))
	if err != nil || len(got) != 1 || got[0].MemTotal != 8000000*1024 {
		t.Fatalf("after a huge block: %d samples (%v)", len(got), err)
	}
}

func TestInfo(t *testing.T) {
	const out = `Last login: Tue Dec 15 10:00:00 2026
@@rc:begin
@@rc:host
web-1
@@rc:os
NAME="Ubuntu"
VERSION="24.04.1 LTS (Noble Numbat)"
PRETTY_NAME="Ubuntu 24.04.1 LTS"
@@rc:sys
Linux
@@rc:kernel
6.8.0-45-generic
@@rc:arch
x86_64
@@rc:model
model name	: Intel(R) Xeon(R) CPU E5-2680 v4   @ 2.40GHz
@@rc:cpus
8
@@rc:mem
MemTotal:       16314660 kB
@@rc:uptime
350735.47 1398487.18
@@rc:end
`
	want := Info{Hostname: "web-1", OS: "Ubuntu 24.04.1 LTS", Kernel: "6.8.0-45-generic", Arch: "x86_64",
		CPUModel: "Intel(R) Xeon(R) CPU E5-2680 v4 @ 2.40GHz", CPUs: 8, MemTotal: 16314660 * 1024, Uptime: 350735}
	if got := infoOf(t, out); got != want {
		t.Fatalf("\n got %+v\nwant %+v", got, want)
	}

	// A Raspberry Pi, a quoted and escaped name, no PRETTY_NAME, and a machine without /proc.
	cases := []struct{ os, model, wantOS, wantModel string }{
		{"PRETTY_NAME='Debian GNU/Linux 12 (bookworm)'", "Hardware\t: BCM2835", "Debian GNU/Linux 12 (bookworm)", "BCM2835"},
		{`PRETTY_NAME="Fancy \"OS\" \\ 1"`, "Processor\t: ARMv7 Processor rev 4 (v7l)", `Fancy "OS" \ 1`, "ARMv7 Processor rev 4 (v7l)"},
		{"NAME=Alpine\nVERSION=3.20", "", "Alpine 3.20", ""},
		{"", "", "Darwin", ""},
	}
	for _, c := range cases {
		text := "@@rc:begin\n@@rc:os\n" + c.os + "\n@@rc:sys\nDarwin\n@@rc:model\n" + c.model + "\n@@rc:end\n"
		if got := infoOf(t, text); got.OS != c.wantOS || got.CPUModel != c.wantModel {
			t.Errorf("%q: os %q model %q", c.os, got.OS, got.CPUModel)
		}
	}
}

func infoOf(t *testing.T, text string) Info {
	t.Helper()
	var b blocks
	sc := newScanner(strings.NewReader(text))
	for sc.Scan() {
		if blk, _ := b.add(sc.Text()); blk != nil {
			return parseInfo(blk)
		}
	}
	t.Fatal("no block")
	return Info{}
}

// The window is written against these names.
func TestJSONNames(t *testing.T) {
	keys := func(v any) []string {
		b, _ := json.Marshal(v)
		var m map[string]any
		json.Unmarshal(b, &m)
		var k []string
		for name := range m {
			k = append(k, name)
		}
		slices.Sort(k)
		return k
	}
	sorted := func(s ...string) []string { slices.Sort(s); return s }
	if got, want := keys(Sample{}), sorted("at", "cpu", "cpus", "load", "memTotal", "memUsed", "swapTotal",
		"swapUsed", "disks", "rx", "tx", "uptime", "users"); !slices.Equal(got, want) {
		t.Errorf("Sample: %v", got)
	}
	if got, want := keys(Disk{}), sorted("mount", "size", "used"); !slices.Equal(got, want) {
		t.Errorf("Disk: %v", got)
	}
	if got, want := keys(Info{}), sorted("hostname", "os", "kernel", "arch", "cpuModel", "cpus", "memTotal", "uptime"); !slices.Equal(got, want) {
		t.Errorf("Info: %v", got)
	}
}

func TestEverySecond(t *testing.T) {
	for every, want := range map[time.Duration]string{
		0: "sleep 1", 300 * time.Millisecond: "sleep 1", time.Second: "sleep 1",
		1500 * time.Millisecond: "sleep 2", 2 * time.Second: "sleep 2", time.Minute: "sleep 60",
	} {
		if s := script(every); !strings.Contains(s, "\t"+want+" >/dev/null\n") || strings.Contains(s, "{every}") {
			t.Errorf("%v: want %q", every, want)
		}
	}
}

func TestLongLines(t *testing.T) {
	sc := newScanner(strings.NewReader(strings.Repeat("x", 3*maxLine+10) + "\r\nabc\r\nlast"))
	var got []string
	for sc.Scan() {
		got = append(got, sc.Text())
	}
	if sc.Err() != nil || len(got) != 6 || len(got[0]) != maxLine || got[3] != "xxxxxxxxxx" || got[4] != "abc" || got[5] != "last" {
		t.Fatalf("err %v, %d lines", sc.Err(), len(got))
	}
	var tl tail
	fmt.Fprintf(&tl, "%s\nfirst\n", strings.Repeat("y", 5000))
	fmt.Fprintf(&tl, "sh: 1: \x1b[31mboom\x1b[0m\n\n")
	if s := tl.last(); s != "sh: 1: [31mboom[0m" || len(tl.buf) > tailMax {
		t.Fatalf("tail %q (%d bytes)", s, len(tl.buf))
	}
}

// ---- garbage never panics ----

// checkSample checks what must hold for any sample, whatever the server sent.
func checkSample(t *testing.T, s Sample) {
	t.Helper()
	if _, err := json.Marshal(s); err != nil {
		t.Fatalf("JSON: %v (%+v)", err, s)
	}
	if s.CPU != -1 && !(s.CPU >= 0 && s.CPU <= 100) {
		t.Fatalf("cpu %v", s.CPU)
	}
	if s.RxRate != -1 && !(s.RxRate >= 0) || s.TxRate != -1 && !(s.TxRate >= 0) || math.IsInf(s.RxRate+s.TxRate, 0) {
		t.Fatalf("rates %v %v", s.RxRate, s.TxRate)
	}
	for _, l := range s.Load {
		if !(l >= 0) || math.IsInf(l, 0) {
			t.Fatalf("load %v", s.Load)
		}
	}
	if s.Disks == nil || len(s.Disks) > maxDisks {
		t.Fatalf("disks %#v", s.Disks)
	}
	if s.MemUsed > s.MemTotal || s.SwapUsed > s.SwapTotal || s.Users < -1 || s.CPUs < 0 || s.Uptime < 0 {
		t.Fatalf("%+v", s)
	}
}

var junk = []string{
	"",
	"\x00\x01\x02\xff\xfe",
	"@@rc:",
	"@@rc:end\n@@rc:end\n@@rc:begin",
	"@@rc:begin\n@@rc:begin\n@@rc:end\n@@rc:end",
	"@@rc:begin\n@@rc:stat\ncpu\ncpu 1\ncpux 1 2 3 4\n@@rc:end",
	"@@rc:begin\n@@rc:stat\ncpu 99999999999999999999999 1 2 3 4\n@@rc:end",
	"@@rc:begin\n@@rc:stat\ncpu 72057594037927935 72057594037927935 72057594037927935 72057594037927935 72057594037927935 72057594037927935 72057594037927935 72057594037927935\n@@rc:end",
	"@@rc:begin\n@@rc:stat\ncpu -1 -2 -3 -4\n@@rc:end",
	"@@rc:begin\n@@rc:load\nNaN Inf -Inf\n@@rc:uptime\n1e400 5\n@@rc:end",
	"@@rc:begin\n@@rc:load\n1e308 1e308 -0\n@@rc:uptime\nNaN\n@@rc:end",
	"@@rc:begin\n@@rc:mem\nMemTotal: 18446744073709551615 kB\nMemAvailable: 1 kB\nSwapTotal: 5 kB\nSwapFree: 10 kB\nCached: 18446744073709551615 kB\n@@rc:end",
	"@@rc:begin\n@@rc:mem\nMemTotal: 10 kB\nMemFree: 18446744073709551615 kB\nBuffers: 18446744073709551615 kB\n:\n: kB\n@@rc:end",
	"@@rc:begin\n@@rc:net\n:\n::::\nlo:\neth0: a b c d e f g h i\neth0: 1 2 3 4 5 6 7 8 18446744073709551615\n@@rc:end",
	"@@rc:begin\n@@rc:net\neth0: 18446744073709551615 0 0 0 0 0 0 0 18446744073709551615\neth1: 18446744073709551615 0 0 0 0 0 0 0 1\n@@rc:end",
	"@@rc:begin\n@@rc:df\n%\n/dev/x t 1 2 3 4%\n/dev/x 18446744073709551615 18446744073709551615 0 100% /\n/dev/y t 1 1 1 1% \n a b c d e f g h\n@@rc:end",
	"@@rc:begin\n@@rc:users\n-5\n@@rc:cpus\n-3\n99999999999\n@@rc:end",
	"@@rc:begin\n@@rc:stat\ncpu 1 2 3 4",
	strings.Repeat("x", 3*maxLine) + "\n@@rc:begin\n@@rc:end",
	"@@rc:begin\n@@rc:df\n/dev/sda1 ext4 1 1 0 100% /" + strings.Repeat("m\x1b\x00", 70000) + "\n@@rc:end",
	"@@rc:begin\n@@rc:" + strings.Repeat("s", 100000) + "\nfoo\n@@rc:end",
}

func TestJunk(t *testing.T) {
	for _, j := range junk {
		parseAnything(t, j)
	}
}

// parseAnything feeds data as watch output (three times, a second apart) and as info output.
func parseAnything(t *testing.T, data string) {
	var d decoder
	at := time.Unix(1000, 0)
	for range 3 {
		got, _ := feedAll(&d, data, at)
		for _, s := range got {
			checkSample(t, s)
		}
		at = at.Add(time.Second)
	}
	var b blocks
	sc := newScanner(strings.NewReader(data))
	for sc.Scan() {
		if blk, _ := b.add(sc.Text()); blk != nil {
			if _, err := json.Marshal(parseInfo(blk)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range append([]string{block1, block2, block1 + block2}, junk[:18]...) {
		f.Add(s)
	}
	f.Fuzz(parseAnything)
}

// ---- an SSH server in the test ----

var hostKey ssh.Signer

func init() {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, _ = ssh.NewSignerFromKey(k)
}

// server is an SSH server in the test on 127.0.0.1. Like sshd, it runs the command of an exec request
// with sh -c, here, the channel as its stdin and stdout (on this Linux machine the real script reads
// the real /proc), and sends a signal request to the command's process group.
type server struct {
	addr          string
	refuseExec    bool   // say no to exec requests
	refuseChannel bool   // say no to new channels
	replace       string // run this instead of the command asked for
	running       atomic.Int32
	mu            sync.Mutex
	asked, ended  []string // the commands asked for; how each one ended
	signals       []string // the signals asked for
}

func startServer(t *testing.T, s *server) *server {
	if runtime.GOOS == "windows" {
		t.Skip("the test server runs the scripts with sh, as a Linux server does")
	}
	t.Helper()
	conf := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if c.User() == "tester" && string(p) == "secret" {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	conf.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s.addr = ln.Addr().String()
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(nc, conf)
		}
	}()
	return s
}

func (s *server) serve(nc net.Conn, conf *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, conf)
	if err != nil {
		nc.Close()
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		if nch.ChannelType() != "session" || s.refuseChannel {
			nch.Reject(ssh.Prohibited, "open failed")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			return
		}
		go s.session(ch, creqs)
	}
}

func (s *server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	var cmd *exec.Cmd
	for r := range reqs {
		var sig struct{ Name string }
		if r.Type == "signal" && ssh.Unmarshal(r.Payload, &sig) == nil {
			s.mu.Lock()
			s.signals = append(s.signals, sig.Name)
			s.mu.Unlock()
			if cmd != nil && sig.Name == "TERM" {
				killGroup(cmd)
			}
			continue
		}
		var m struct{ Command string }
		if r.Type != "exec" || cmd != nil || s.refuseExec || ssh.Unmarshal(r.Payload, &m) != nil {
			r.Reply(false, nil)
			continue
		}
		s.mu.Lock()
		s.asked = append(s.asked, m.Command)
		s.mu.Unlock()
		if s.replace != "" {
			m.Command = s.replace
		}
		cmd = exec.Command("sh", "-c", m.Command)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
		cmd.SysProcAttr = groupAttr()
		cmd.WaitDelay = 2 * time.Second
		if err := cmd.Start(); err != nil {
			r.Reply(false, nil)
			cmd = nil
			continue
		}
		r.Reply(true, nil)
		s.running.Add(1)
		go func(cmd *exec.Cmd) {
			defer s.running.Add(-1)
			err := cmd.Wait()
			code := 0
			if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
				code = 255
				if ee.ExitCode() >= 0 {
					code = ee.ExitCode()
				}
			}
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{uint32(code)}))
			ch.Close()
			s.mu.Lock()
			s.ended = append(s.ended, fmt.Sprint(cmd.ProcessState))
			s.mu.Unlock()
		}(cmd)
	}
}

// idle waits until no command runs on the server.
func (s *server) idle(t *testing.T, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for s.running.Load() > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the command on the server still runs after %v", within)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func dial(t *testing.T, s *server) *ssh.Client {
	t.Helper()
	c, err := ssh.Dial("tcp", s.addr, &ssh.ClientConfig{
		User:            "tester",
		Auth:            []ssh.AuthMethod{ssh.Password("secret")},
		HostKeyCallback: ssh.FixedHostKey(hostKey.PublicKey()),
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// goroutines counts goroutines once the count holds still.
func goroutines() int {
	n := runtime.NumGoroutine()
	for range 50 {
		time.Sleep(10 * time.Millisecond)
		m := runtime.NumGoroutine()
		if m == n {
			break
		}
		n = m
	}
	return n
}

// settle waits for the goroutines to come back down to n.
func settle(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > n {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<20)
			t.Fatalf("%d goroutines left behind:\n%s", runtime.NumGoroutine()-n, buf[:runtime.Stack(buf, true)])
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ---- over SSH ----

func TestWatchOverSSH(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the real script for a few seconds")
	}
	s := startServer(t, &server{})
	c := dial(t, s)
	before := goroutines()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan Sample, 16)
	done := make(chan error, 1)
	go func() { done <- Watch(ctx, c, time.Second, func(s Sample) { got <- s }) }()
	var samples []Sample
	timeout := time.After(15 * time.Second)
	for len(samples) < 3 {
		select {
		case smp := <-got:
			samples = append(samples, smp)
		case err := <-done:
			t.Fatalf("Watch ended after %d samples: %v", len(samples), err)
		case <-timeout:
			t.Fatalf("%d samples in 15 s", len(samples))
		}
	}
	cancel()
	stopped := time.Now()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Watch returned %v when stopped", err)
		}
		t.Logf("Watch returned %v after the stop", time.Since(stopped).Round(time.Millisecond))
	case <-time.After(3 * time.Second):
		t.Fatal("Watch didn't return within 3 s of the stop")
	}

	for i, smp := range samples {
		checkSample(t, smp)
		b, _ := json.Marshal(smp)
		t.Logf("sample %d: %s", i+1, b)
		if smp.MemTotal == 0 || smp.MemUsed == 0 || smp.CPUs <= 0 || smp.Uptime <= 0 || len(smp.Disks) == 0 || smp.Disks[0].Size == 0 {
			t.Errorf("sample %d is missing readings: %+v", i+1, smp)
		}
		if !slices.IsSortedFunc(smp.Disks, func(a, b Disk) int { return cmp.Compare(b.Size, a.Size) }) {
			t.Errorf("disks not largest first: %+v", smp.Disks)
		}
	}
	if samples[0].CPU != -1 || samples[0].RxRate != -1 || samples[0].TxRate != -1 {
		t.Errorf("first sample has CPU/rates: %+v", samples[0])
	}
	for _, smp := range samples[1:] {
		if smp.CPU < 0 || smp.CPU > 100 || smp.RxRate < 0 || smp.TxRate < 0 {
			t.Errorf("CPU %v rx %v tx %v", smp.CPU, smp.RxRate, smp.TxRate)
		}
	}
	if gap := samples[2].At - samples[1].At; gap < 500 || gap > 3000 {
		t.Errorf("%d ms between samples, every 1 s asked", gap)
	}

	// The script on the server has ended, and nothing is left running here.
	s.idle(t, 5*time.Second)
	settle(t, before)

	// Stopped in the middle of a long sleep: the TERM signal ends the script at once, instead of at
	// its next print in 30 s (sshd sends it to the session's process group, as this server does).
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	got2, done2 := make(chan Sample, 4), make(chan error, 1)
	go func() { done2 <- Watch(ctx, c, 30*time.Second, func(s Sample) { got2 <- s }) }()
	select {
	case <-got2:
	case err := <-done2:
		t.Fatalf("Watch ended: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("no sample in 10 s")
	}
	cancel()
	if err := <-done2; err != nil {
		t.Fatal(err)
	}
	s.idle(t, 2*time.Second)
	settle(t, before)
	s.mu.Lock()
	defer s.mu.Unlock()
	t.Logf("asked %q, signals %q, ended %q", s.asked, s.signals, s.ended)
	if !slices.Equal(s.asked, []string{"sh -s", "sh -s"}) || !slices.Contains(s.signals, "TERM") {
		t.Errorf("asked %q, signals %q", s.asked, s.signals)
	}
}

func TestReadInfoOverSSH(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the real script")
	}
	s := startServer(t, &server{})
	c := dial(t, s)
	before := goroutines()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	in, err := ReadInfo(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", in)
	if in.Kernel == "" || in.OS == "" || in.Arch == "" || in.Hostname == "" || in.CPUs <= 0 || in.MemTotal == 0 || in.Uptime <= 0 {
		t.Fatalf("missing facts: %+v", in)
	}
	if runtime.GOARCH == "amd64" && in.CPUModel == "" {
		t.Errorf("no CPU model on amd64")
	}
	s.idle(t, 5*time.Second)
	settle(t, before)

	// A login script that greets without a newline doesn't hide the block.
	g := startServer(t, &server{replace: "printf 'Welcome, no newline'; exec sh -s"})
	if in, err := ReadInfo(ctx, dial(t, g)); err != nil || in.Kernel == "" {
		t.Fatalf("after a greeting: %+v, %v", in, err)
	}

	// Stopped before it ends: it returns at once.
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := ReadInfo(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

// When the server says no, or isn't Linux, or the command breaks, Watch says so at once.
func TestServerSaysNo(t *testing.T) {
	cases := []struct {
		name                      string
		refuseExec, refuseChannel bool
		replace                   string
		want                      string // in the message
		samples                   int
	}{
		{"exec refused", true, false, "", "refused to run a command", 0},
		{"channel refused", false, true, "", "MaxSessions", 0},
		{"not Linux", false, false, "cat >/dev/null; echo @@rc:noproc", "has no /proc", 0},
		{"no shell", false, false, "cat >/dev/null; echo 'sh: 1: sh: not found' >&2; exit 127", "didn't start on the server: sh: 1: sh: not found", 0},
		{"no output", false, false, "cat >/dev/null; echo 'This account is currently not available.'", "didn't start on the server: This account is currently not available.", 0},
		{"breaks", false, false, "cat >/dev/null; printf '@@rc:begin\\n@@rc:end\\n'; echo bye >&2", "server closed its channel (bye)", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := startServer(t, &server{refuseExec: tc.refuseExec, refuseChannel: tc.refuseChannel, replace: tc.replace})
			c := dial(t, s)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			n := 0
			t0 := time.Now()
			err := Watch(ctx, c, time.Second, func(Sample) { n++ })
			if took := time.Since(t0); took > 3*time.Second {
				t.Fatalf("took %v", took)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || n != tc.samples {
				t.Fatalf("err %v, %d samples", err, n)
			}
			if (tc.name == "not Linux") != errors.Is(err, ErrUnsupported) {
				t.Fatalf("ErrUnsupported? %v", err)
			}
			if tc.refuseExec || tc.refuseChannel {
				if _, err := ReadInfo(ctx, c); err == nil || !strings.Contains(err.Error(), "system info") {
					t.Fatalf("ReadInfo: %v", err)
				}
			}
			s.idle(t, 5*time.Second)
		})
	}

	// No connection, or stopped before it started.
	if err := Watch(context.Background(), nil, time.Second, nil); err == nil {
		t.Fatal("no error without a connection")
	}
	if _, err := ReadInfo(context.Background(), nil); err == nil {
		t.Fatal("no error without a connection")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Watch(ctx, nil, time.Second, nil); err != errNoConnection {
		t.Fatalf("got %v", err)
	}
}

// ---- the scripts under the shells servers have as sh ----

// The scripts run under dash, bash (POSIX mode), busybox ash with busybox's own tools (its df has no
// -l), dash with SIGPIPE ignored, and dash without who. Each gives good samples, and ends at its next
// print once nobody reads its output.
func TestScriptsUnderShells(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the watch script for a few seconds")
	}
	noWho := t.TempDir()
	for _, tool := range []string{"cat", "df", "grep", "nproc", "sleep", "uname", "wc"} {
		if p, err := exec.LookPath(tool); err == nil {
			os.Symlink(p, filepath.Join(noWho, tool))
		}
	}
	cases := []struct {
		name string
		argv []string
		path string // PATH, if not this one
		who  bool   // who is there
	}{
		{"dash", []string{"dash", "-s"}, "", true},
		{"bash", []string{"bash", "--posix", "-s"}, "", true},
		{"busybox", []string{"busybox", "sh", "-s"}, "", true},
		{"dash, SIGPIPE ignored", []string{"dash", "-c", "trap '' PIPE; exec dash -s"}, "", true},
		{"dash without who", []string{"dash", "-s"}, noWho, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bin, err := exec.LookPath(tc.argv[0])
			if err != nil {
				t.Skipf("no %s here", tc.argv[0])
			}
			env := os.Environ()
			if tc.path != "" {
				env = append(env, "PATH="+tc.path)
			}
			command := func(script string) *exec.Cmd {
				cmd := exec.Command(bin, tc.argv[1:]...)
				cmd.Env = env
				cmd.Stdin = strings.NewReader(script)
				return cmd
			}

			out, err := command(infoScript).Output()
			if err != nil {
				t.Fatalf("info script: %v", err)
			}
			in := infoOf(t, string(out))
			if in.Kernel == "" || in.OS == "" || in.Arch == "" || in.Hostname == "" || in.CPUs <= 0 || in.MemTotal == 0 {
				t.Fatalf("info: %+v", in)
			}

			// without /proc/stat: the noproc marker, and nothing else
			out, err = command(strings.ReplaceAll(script(time.Second), "/proc/stat", "/nonexistent/stat")).Output()
			if err != nil || string(out) != "\n@@rc:noproc\n" {
				t.Fatalf("noproc: %q, %v", out, err)
			}

			cmd := command(script(time.Second))
			stdout, _ := cmd.StdoutPipe()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			kill := time.AfterFunc(15*time.Second, func() { cmd.Process.Kill() })
			defer kill.Stop()
			var d decoder
			var got []Sample
			sc := newScanner(stdout)
			for len(got) < 2 && sc.Scan() {
				s, err := d.feed(sc.Text(), time.Now())
				if err != nil {
					t.Fatal(err)
				}
				if s != nil {
					got = append(got, *s)
				}
			}
			stdout.Close() // nobody reads any more
			exited := make(chan error, 1)
			go func() { exited <- cmd.Wait() }()
			select {
			case err := <-exited:
				t.Logf("the script ended: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatal("the script runs on after its output is gone")
			}
			if len(got) != 2 {
				t.Fatalf("%d samples", len(got))
			}
			for _, s := range got {
				checkSample(t, s)
				if s.MemTotal == 0 || s.CPUs <= 0 || s.Uptime <= 0 || len(s.Disks) == 0 || (s.Users >= 0) != tc.who {
					t.Fatalf("%+v", s)
				}
			}
			if s := got[1]; s.CPU < 0 || s.CPU > 100 || s.RxRate < 0 || s.TxRate < 0 {
				t.Fatalf("second sample: %+v", s)
			}
		})
	}
}
