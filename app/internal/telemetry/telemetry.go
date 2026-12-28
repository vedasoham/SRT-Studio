// Package telemetry reads how a server is doing (CPU, memory, disks, network, load) and what it is
// (OS, kernel, CPU model), over the session's existing SSH connection. Nothing is installed on the
// server: a short POSIX sh script goes in on the stdin of one command channel and reads /proc, so it
// works whatever the login shell is (bash, zsh, fish, dash). The window runs it only while its panel
// shows it. A stop sends TERM and closes the channel: the script ends at once (OpenSSH), or at its
// next print on servers that don't pass signals on.
package telemetry

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

// Disk is one local file system.
type Disk struct {
	Mount string `json:"mount"`
	Size  uint64 `json:"size"` // bytes
	Used  uint64 `json:"used"` // bytes
}

// Sample is one reading of the server.
type Sample struct {
	At        int64      `json:"at"`        // Unix ms, when it was read (local clock)
	CPU       float64    `json:"cpu"`       // % busy since the previous sample, 0-100; -1 for the first sample (no previous reading)
	CPUs      int        `json:"cpus"`      // 0 if unknown
	Load      [3]float64 `json:"load"`      // 1, 5, 15 minutes
	MemTotal  uint64     `json:"memTotal"`  // bytes
	MemUsed   uint64     `json:"memUsed"`   // MemTotal - MemAvailable; MemTotal - (MemFree+Buffers+Cached) if MemAvailable is missing
	SwapTotal uint64     `json:"swapTotal"` // bytes
	SwapUsed  uint64     `json:"swapUsed"`  // bytes
	Disks     []Disk     `json:"disks"`     // real local file systems only, largest first, at most 4; never nil
	RxRate    float64    `json:"rx"`        // bytes/s summed over interfaces except lo, since the previous sample; -1 if unknown (first time)
	TxRate    float64    `json:"tx"`        // the same, sent
	Uptime    int64      `json:"uptime"`    // seconds
	Users     int        `json:"users"`     // logged-in users; -1 when unknown
}

// Info is what the server is. "" and 0 mean unknown.
type Info struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`       // PRETTY_NAME from /etc/os-release, else uname -s
	Kernel   string `json:"kernel"`   // uname -r
	Arch     string `json:"arch"`     // uname -m
	CPUModel string `json:"cpuModel"` // first "model name" in /proc/cpuinfo (or "Hardware"/"Processor" on ARM); "" if unknown
	CPUs     int    `json:"cpus"`
	MemTotal uint64 `json:"memTotal"` // bytes
	Uptime   int64  `json:"uptime"`   // seconds
}

// ErrUnsupported: the server has no /proc (not Linux), so there is nothing to read.
var ErrUnsupported = errors.New("Telemetry needs a Linux server: this one has no /proc.")

var errNoConnection = errors.New("Telemetry needs an open connection to the server.")

const (
	mark      = "@@rc:"         // starts the script's marker lines
	maxLine   = 64 << 10        // a longer line comes in pieces
	maxBlock  = 4 << 20         // a bigger block of output is dropped
	maxDisks  = 4               // disks in a sample
	closeWait = 2 * time.Second // how long a stop waits for the server to close the channel
)

// watchScript prints a block of readings, sleeps {every} seconds, and so on until nobody reads its
// output: then its next print kills it (SIGPIPE), or fails and it exits (if SIGPIPE is ignored). It is
// one { } group, so the shell reads all of it before running any of it; POSIX sh only (dash, busybox
// ash), and errors go to /dev/null. The first, empty line ends whatever a login script printed without
// a newline. sleep doesn't hold the channel, so a stop that kills only the shell closes it at once.
// df: -l skips network file systems (a dead NFS server hangs df), -T prints the type; busybox has no
// -l, old busybox no -T. Disks are picked in Go.
const watchScript = `{
LC_ALL=C
export LC_ALL
echo
if [ ! -r /proc/stat ]; then
	echo @@rc:noproc
	exit 0
fi
if df -kPTl / >/dev/null 2>&1; then df='df -kPTl'
elif df -kPT / >/dev/null 2>&1; then df='df -kPT'
else df='df -kP'
fi
w=
if command -v who >/dev/null 2>&1; then w=1; fi
while :; do
	echo @@rc:begin || exit 0
	echo @@rc:stat
	read -r l </proc/stat && printf '%s\n' "$l"
	echo @@rc:cpus
	grep -c '^cpu[0-9]' /proc/stat || nproc
	echo @@rc:mem
	grep -E '^(MemTotal|MemFree|MemAvailable|Buffers|Cached|SwapTotal|SwapFree):' /proc/meminfo
	echo @@rc:load
	read -r l </proc/loadavg && printf '%s\n' "$l"
	echo @@rc:uptime
	read -r l </proc/uptime && printf '%s\n' "$l"
	echo @@rc:net
	cat /proc/net/dev
	echo @@rc:df
	$df
	echo @@rc:users
	if [ -n "$w" ]; then who | wc -l; fi
	echo @@rc:end || exit 0
	sleep {every} >/dev/null
done
} </dev/null 2>/dev/null
`

// infoScript prints the system facts once. Only the first CPU model line is sent, not all of
// /proc/cpuinfo. Without /proc (not Linux) the uname facts still come.
const infoScript = `{
LC_ALL=C
export LC_ALL
echo
echo @@rc:begin
echo @@rc:host
uname -n
echo @@rc:os
for f in /etc/os-release /usr/lib/os-release; do
	if [ -r $f ]; then
		grep -E '^(PRETTY_NAME|NAME|VERSION)=' $f
		break
	fi
done
echo @@rc:sys
uname -s
echo @@rc:kernel
uname -r
echo @@rc:arch
uname -m
echo @@rc:model
grep -m 1 -E '^(model name|Model Name|Processor|Hardware|cpu model|cpu|uarch)[[:space:]]*:' /proc/cpuinfo
echo @@rc:cpus
grep -c '^cpu[0-9]' /proc/stat || nproc || getconf _NPROCESSORS_ONLN
echo @@rc:mem
grep '^MemTotal:' /proc/meminfo
echo @@rc:uptime
read -r l </proc/uptime && printf '%s\n' "$l"
echo @@rc:end
} </dev/null 2>/dev/null
`

// script is the watch script for one sample every `every` (whole seconds, at least 1).
func script(every time.Duration) string {
	secs := max(every, time.Second).Round(time.Second) / time.Second
	return strings.Replace(watchScript, "{every}", strconv.FormatInt(int64(secs), 10), 1)
}

// ---- running ----

// Watch reads a sample every `every` (min 1 s) over one command channel of c until ctx ends, calling
// fn for each sample (from one goroutine, in order). It returns nil when ctx ends, ErrUnsupported for
// non-Linux servers, or an error (worded for the person) if the server refuses the command channel or
// the channel breaks.
func Watch(ctx context.Context, c *ssh.Client, every time.Duration, fn func(Sample)) error {
	if c == nil {
		return errNoConnection
	}
	if ctx.Err() != nil {
		return nil
	}
	// The channel is read on its own goroutine, so a stop never waits long on a server that doesn't
	// answer, and fn is never called once Watch has returned.
	sctx, cancel := context.WithCancel(ctx)
	samples := make(chan Sample)
	result := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		result <- stream(sctx, c, script(every), samples)
	}()
	defer func() {
		cancel()
		select { // let the channel close, so nothing is left running
		case <-finished:
		case <-time.After(closeWait):
		}
	}()
	for {
		select {
		case s := <-samples:
			if fn != nil && ctx.Err() == nil {
				fn(s)
			}
		case err := <-result:
			if ctx.Err() != nil {
				return nil
			}
			return err
		case <-ctx.Done():
			return nil
		}
	}
}

// stream runs the watch script and sends a sample for each block, until ctx ends or the channel does.
func stream(ctx context.Context, c *ssh.Client, script string, out chan<- Sample) error {
	r, err := start(c, script, "telemetry")
	if err != nil {
		return err
	}
	defer r.close()
	stop := context.AfterFunc(ctx, r.stop)
	defer stop()
	var d decoder
	sc := newScanner(r.out)
	for sc.Scan() {
		s, err := d.feed(sc.Text(), time.Now())
		if err != nil {
			return err
		}
		if s == nil {
			continue
		}
		select {
		case out <- *s:
		case <-ctx.Done():
			return nil
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	r.close() // so all of stderr is in
	if d.samples == 0 {
		return r.failed("Telemetry didn't start on the server: ", d.stray, sc.Err())
	}
	msg := "Telemetry stopped: the server closed its channel."
	if why := r.why(""); why != "" {
		msg = "Telemetry stopped: the server closed its channel (" + why + ")."
	}
	return &problem{msg, sc.Err()}
}

// ReadInfo runs one short command and returns the system facts.
func ReadInfo(ctx context.Context, c *ssh.Client) (Info, error) {
	if c == nil {
		return Info{}, errNoConnection
	}
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	type result struct {
		info Info
		err  error
	}
	res := make(chan result, 1)
	go func() {
		info, err := readInfo(ctx, c)
		res <- result{info, err}
	}()
	select {
	case r := <-res:
		return r.info, r.err
	case <-ctx.Done():
		select { // let the channel close, so nothing is left running
		case <-res:
		case <-time.After(closeWait):
		}
		return Info{}, ctx.Err()
	}
}

func readInfo(ctx context.Context, c *ssh.Client) (Info, error) {
	r, err := start(c, infoScript, "system info")
	if err != nil {
		return Info{}, err
	}
	defer r.close()
	stop := context.AfterFunc(ctx, r.stop)
	defer stop()
	var b blocks
	sc := newScanner(io.LimitReader(r.out, maxBlock))
	for sc.Scan() {
		if blk, _ := b.add(sc.Text()); blk != nil {
			return parseInfo(blk), nil
		}
	}
	r.close() // so all of stderr is in
	return Info{}, r.failed("The server didn't send its system info: ", b.stray, sc.Err())
}

// remote is a script running on the server, in its own channel.
type remote struct {
	sess *ssh.Session
	out  io.Reader
	errs tail
	once sync.Once
}

// start opens a channel on c, runs sh -s in it and sends it the script.
func start(c *ssh.Client, script, what string) (*remote, error) {
	sess, err := c.NewSession()
	if err != nil {
		var oe *ssh.OpenChannelError
		switch {
		case errors.As(err, &oe):
			return nil, &problem{fmt.Sprintf("The server refused a channel for %s (%s). It may allow only a few "+
				"per connection: see MaxSessions in its sshd_config.", what, oe.Message), err}
		case errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed):
			return nil, &problem{fmt.Sprintf("The connection to the server is closed, so %s can't start.", what), err}
		}
		return nil, &problem{fmt.Sprintf("The server didn't open a channel for %s: %v.", what, err), err}
	}
	r := &remote{sess: sess}
	in, _ := sess.StdinPipe()
	r.out, _ = sess.StdoutPipe()
	sess.Stderr = &r.errs
	if err := sess.Start("sh -s"); err != nil {
		sess.Close()
		if errors.Is(err, io.EOF) {
			return nil, &problem{fmt.Sprintf("The connection closed before %s could start.", what), err}
		}
		return nil, &problem{fmt.Sprintf("The server refused to run a command for %s: this login may not be allowed to.", what), err}
	}
	_, err = io.WriteString(in, script)
	in.Close() // the shell has the whole script: it runs it, then ends at end of input
	if err != nil {
		r.close()
		return nil, &problem{fmt.Sprintf("The %s script couldn't be sent to the server: %v.", what, err), err}
	}
	return r, nil
}

// stop ends the script now: OpenSSH sends TERM to the session's process group, while it waits for
// the script to end before it answers a close (servers without signals ignore it, and the script
// ends at its next print). Reads end when the channel is closed.
func (r *remote) stop() {
	r.sess.Signal(ssh.SIGTERM)
	r.sess.Close()
}

// close closes the channel and waits until it is gone.
func (r *remote) close() {
	r.once.Do(func() {
		r.sess.Close()
		r.sess.Wait()
	})
}

// why is the last thing the script said on stderr, else stray, for messages.
func (r *remote) why(stray string) string {
	if s := r.errs.last(); s != "" {
		return s
	}
	return stray
}

// failed is the error for a script that ended before its first block: what it said, if anything.
func (r *remote) failed(prefix, stray string, err error) error {
	why := r.why(stray)
	if why == "" {
		why = "the command ended without output"
	}
	if !strings.ContainsAny(why[len(why)-1:], ".!?") {
		why += "."
	}
	return &problem{prefix + why, err}
}

// tail keeps the end of what the script wrote on stderr.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailMax = 1024

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	if len(p) > tailMax {
		p = p[len(p)-tailMax:]
	}
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - tailMax; extra > 0 {
		t.buf = append(t.buf[:0], t.buf[extra:]...)
	}
	return n, nil
}

// last is the last line in it.
func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(string(t.buf))
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return clean(s, 200)
}

// problem is an error in words for the person, with the error underneath for the log.
type problem struct {
	msg string
	err error
}

func (p *problem) Error() string { return p.msg }
func (p *problem) Unwrap() error { return p.err }

// ---- reading the output ----

// newScanner splits r into lines. A line longer than maxLine comes in pieces instead of ending the scan.
func newScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 16<<10), maxLine)
	sc.Split(splitLines)
	return sc
}

func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 && i < maxLine {
		return i + 1, bytes.TrimSuffix(data[:i], []byte{'\r'}), nil
	}
	if len(data) >= maxLine {
		return maxLine, data[:maxLine], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), bytes.TrimSuffix(data, []byte{'\r'}), nil
	}
	return 0, nil, nil
}

// blocks gathers the script's output into blocks of named sections, between the begin and end
// markers. Lines outside a block (a login script's greeting, say) are skipped.
type blocks struct {
	in    bool
	sec   string
	cur   map[string][]string
	size  int
	stray string // the last line seen outside a block, for messages
}

// add takes one line and returns a block when one is complete, or ErrUnsupported.
func (b *blocks) add(line string) (map[string][]string, error) {
	if b.in {
		if b.size += len(line) + 1; b.size > maxBlock { // not ours, or broken: drop it
			b.in, b.cur = false, nil
		}
	}
	name, isMark := strings.CutPrefix(line, mark)
	if !isMark {
		switch {
		case b.in && b.sec != "":
			b.cur[b.sec] = append(b.cur[b.sec], line)
		case !b.in:
			if s := clean(line, 200); s != "" {
				b.stray = s
			}
		}
		return nil, nil
	}
	switch name = strings.TrimSpace(name); name {
	case "noproc":
		return nil, ErrUnsupported
	case "begin": // a block without an end before it is dropped
		b.in, b.sec, b.cur, b.size = true, "", map[string][]string{}, 0
	case "end":
		if b.in {
			blk := b.cur
			b.in, b.cur = false, nil
			return blk, nil
		}
	default:
		if b.in {
			b.sec = name
		}
	}
	return nil, nil
}

// decoder turns the watch script's output into samples.
type decoder struct {
	blocks
	prev    *counters
	samples int
}

// feed takes one line, read at `at`. It returns a sample when a block ends, or ErrUnsupported.
func (d *decoder) feed(line string, at time.Time) (*Sample, error) {
	blk, err := d.add(line)
	if blk == nil || err != nil {
		return nil, err
	}
	s, c := parseBlock(blk, at)
	if d.prev != nil {
		deltas(&s, d.prev, &c)
	}
	d.prev = &c
	d.samples++
	return &s, nil
}

// counters are the running totals that CPU and the rates are worked out from.
type counters struct {
	at          time.Time
	cpu         bool                 // busy and total are known
	busy, total uint64               // CPU time in ticks
	net         map[string][2]uint64 // bytes received and sent, by interface (no lo); nil if unknown
}

// parseBlock reads one block. CPU and the rates stay unknown: they need the previous block.
func parseBlock(b map[string][]string, at time.Time) (Sample, counters) {
	s := Sample{At: at.UnixMilli(), CPU: -1, RxRate: -1, TxRate: -1, Users: -1}
	c := counters{at: at, net: netdev(b["net"])}
	c.busy, c.total, c.cpu = cpuTimes(b["stat"])
	s.CPUs = count(b["cpus"])
	s.Load = loads(b["load"])
	m := meminfo(b["mem"])
	if total, ok := m["MemTotal"]; ok {
		s.MemTotal = total
		if avail, ok := m["MemAvailable"]; ok {
			s.MemUsed = sub(total, avail)
		} else if free, ok := m["MemFree"]; ok { // kernels before 3.14
			s.MemUsed = sub(total, add(free, add(m["Buffers"], m["Cached"])))
		}
	}
	if total, ok := m["SwapTotal"]; ok {
		s.SwapTotal = total
		if free, ok := m["SwapFree"]; ok {
			s.SwapUsed = sub(total, free)
		}
	}
	s.Disks = disks(b["df"])
	s.Uptime = uptime(b["uptime"])
	if u := b["users"]; len(u) > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(u[0])); err == nil && n >= 0 && n <= 1<<20 {
			s.Users = n
		}
	}
	return s, c
}

// deltas works out CPU and the rates from the previous block. A counter that went back (a reset or
// a wrap) leaves its value unknown.
func deltas(s *Sample, prev, cur *counters) {
	if prev.cpu && cur.cpu && cur.total > prev.total && cur.busy >= prev.busy {
		s.CPU = min(100, 100*float64(cur.busy-prev.busy)/float64(cur.total-prev.total))
	}
	dt := cur.at.Sub(prev.at).Seconds()
	if dt <= 0 || prev.net == nil || cur.net == nil {
		return
	}
	var rx, tx float64
	rxOK, txOK := true, true
	for name, n := range cur.net { // interfaces that came or went since are left out
		p, ok := prev.net[name]
		if !ok {
			continue
		}
		if n[0] < p[0] {
			rxOK = false
		} else {
			rx += float64(n[0] - p[0])
		}
		if n[1] < p[1] {
			txOK = false
		} else {
			tx += float64(n[1] - p[1])
		}
	}
	if rxOK {
		s.RxRate = rx / dt
	}
	if txOK {
		s.TxRate = tx / dt
	}
}

const maxTicks = 1 << 56 // more than any real counter; keeps the sums from overflowing

// cpuTimes reads the "cpu" line of /proc/stat: busy and total ticks. Idle is idle + iowait; guest
// time is already in user and nice.
func cpuTimes(lines []string) (busy, total uint64, ok bool) {
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var v [8]uint64 // user nice system idle iowait irq softirq steal
		for i := range v {
			if i+1 >= len(f) {
				break
			}
			n, err := strconv.ParseUint(f[i+1], 10, 64)
			if err != nil || n > maxTicks {
				return 0, 0, false
			}
			v[i] = n
		}
		busy = v[0] + v[1] + v[2] + v[5] + v[6] + v[7]
		return busy, busy + v[3] + v[4], true
	}
	return 0, 0, false
}

// count is the first positive number among the lines (grep -c may say 0 before nproc answers).
func count(lines []string) int {
	for _, l := range lines {
		if n, err := strconv.Atoi(strings.TrimSpace(l)); err == nil && n > 0 && n <= 1<<20 {
			return n
		}
	}
	return 0
}

// loads reads /proc/loadavg.
func loads(lines []string) (l [3]float64) {
	if len(lines) > 0 {
		f := strings.Fields(lines[0])
		for i := 0; i < len(l) && i < len(f); i++ {
			l[i] = number(f[i])
		}
	}
	return l
}

// uptime reads /proc/uptime: whole seconds.
func uptime(lines []string) int64 {
	if len(lines) == 0 {
		return 0
	}
	f := strings.Fields(lines[0])
	if len(f) == 0 {
		return 0
	}
	if v := number(f[0]); v < 1e15 {
		return int64(v)
	}
	return 0
}

// number is a finite number >= 0, else 0 (NaN would break the JSON).
func number(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

// meminfo reads /proc/meminfo lines ("MemTotal:  8000000 kB") into bytes by name.
func meminfo(lines []string) map[string]uint64 {
	m := map[string]uint64{}
	for _, l := range lines {
		k, v, ok := strings.Cut(l, ":")
		f := strings.Fields(v)
		if !ok || len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		if len(f) > 1 && f[1] == "kB" {
			n = kib(n)
		}
		m[strings.TrimSpace(k)] = n
	}
	return m
}

// netdev reads /proc/net/dev: bytes received and sent by interface, without lo. nil if none is there.
// Old kernels print no space after the colon.
func netdev(lines []string) map[string][2]uint64 {
	var m map[string][2]uint64
	for _, l := range lines {
		name, rest, ok := strings.Cut(l, ":")
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if !ok || name == "" || len(f) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(f[0], 10, 64)
		tx, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if m == nil {
			m = map[string][2]uint64{}
		}
		if name != "lo" {
			m[name] = [2]uint64{rx, tx}
		}
	}
	return m
}

// notDisks are file system types, and the device names df shows for them when it can't show the
// type (busybox), that aren't disks of this server.
var notDisks = map[string]bool{
	// in memory, or the kernel's
	"tmpfs": true, "devtmpfs": true, "ramfs": true, "proc": true, "sysfs": true, "devpts": true, "rootfs": true,
	"cgroup": true, "cgroup2": true, "debugfs": true, "tracefs": true, "securityfs": true, "pstore": true,
	"bpf": true, "configfs": true, "fusectl": true, "mqueue": true, "hugetlbfs": true, "autofs": true,
	"binfmt_misc": true, "rpc_pipefs": true, "nsfs": true, "selinuxfs": true, "nfsd": true, "devfs": true,
	"efivarfs": true, "fuse.lxcfs": true, "fuse.gvfsd-fuse": true, "fuse.portal": true,
	"none": true, "udev": true, "shm": true, "run": true, "dev": true, "mdev": true, "cgroup_root": true,
	// layers and read-only images (containers, snaps, CDs)
	"overlay": true, "overlayfs": true, "aufs": true, "squashfs": true, "fuse.snapfuse": true, "iso9660": true,
	// on other machines; df can hang on a dead one
	"nfs": true, "nfs4": true, "cifs": true, "smb3": true, "smbfs": true, "fuse.sshfs": true, "9p": true,
	"afs": true, "ceph": true, "fuse.ceph": true, "glusterfs": true, "fuse.glusterfs": true, "lustre": true,
	"fuse.rclone": true, "davfs": true, "fuse.davfs": true,
}

type dfEntry struct {
	dev, typ, mount string
	size, used      uint64 // bytes
}

// disks picks the disks from df output: no pseudo, image or network file systems, each device once
// (at its shortest mount point), largest first, at most maxDisks. If none is left, / is shown anyway
// (in a container it is an overlay).
func disks(lines []string) []Disk {
	var root *dfEntry
	byDev := map[string]dfEntry{}
	for _, l := range lines {
		e, ok := dfLine(l)
		if !ok || e.size == 0 {
			continue
		}
		if e.mount == "/" {
			root = &e
		}
		if !e.isDisk() {
			continue
		}
		if b, ok := byDev[e.dev]; !ok || len(e.mount) < len(b.mount) || len(e.mount) == len(b.mount) && e.mount < b.mount {
			byDev[e.dev] = e
		}
	}
	out := []Disk{}
	for _, e := range byDev {
		out = append(out, Disk{Mount: clean(e.mount, 512), Size: e.size, Used: e.used})
	}
	if len(out) == 0 && root != nil {
		out = append(out, Disk{Mount: "/", Size: root.size, Used: root.used})
	}
	slices.SortFunc(out, func(a, b Disk) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Mount, b.Mount))
	})
	return out[:min(len(out), maxDisks)]
}

// isDisk says the type isn't in notDisks; without a type, the device name tells (and host:/path or
// //host/share is on another machine).
func (e dfEntry) isDisk() bool {
	if e.typ != "" {
		return !notDisks[e.typ]
	}
	return !notDisks[e.dev] && !strings.Contains(e.dev, ":/") && !strings.HasPrefix(e.dev, "//")
}

// dfLine reads one line of df -kP output, with or without the Type column (-T). The mount point is
// the rest of the line, so it may have spaces.
func dfLine(l string) (dfEntry, bool) {
	for _, n := range []int{6, 5} { // Filesystem [Type] 1024-blocks Used Available Capacity, then the mount
		f, mount := fields(l, n)
		if len(f) < n || mount == "" || !strings.HasSuffix(f[n-1], "%") {
			continue
		}
		size, err1 := strconv.ParseUint(f[n-4], 10, 64)
		used, err2 := strconv.ParseUint(f[n-3], 10, 64)
		_, err3 := strconv.ParseUint(f[n-2], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		e := dfEntry{dev: f[0], mount: mount, size: kib(size), used: kib(used)}
		if n == 6 {
			e.typ = f[1]
		}
		return e, true
	}
	return dfEntry{}, false
}

// fields splits off the first n blank-separated fields of l, and returns them with the rest of the line.
func fields(l string, n int) ([]string, string) {
	f := make([]string, 0, n)
	for len(f) < n {
		l = strings.TrimLeft(l, " \t")
		i := strings.IndexAny(l, " \t")
		if i < 0 {
			if l != "" {
				f = append(f, l)
			}
			return f, ""
		}
		f = append(f, l[:i])
		l = l[i:]
	}
	return f, strings.TrimLeft(l, " \t")
}

// ---- system info ----

// parseInfo reads the block of the info script.
func parseInfo(b map[string][]string) Info {
	in := Info{
		Hostname: first(b["host"]),
		OS:       osName(b["os"]),
		Kernel:   first(b["kernel"]),
		Arch:     first(b["arch"]),
		CPUModel: cpuModel(b["model"]),
		CPUs:     count(b["cpus"]),
		MemTotal: meminfo(b["mem"])["MemTotal"],
		Uptime:   uptime(b["uptime"]),
	}
	if in.OS == "" {
		in.OS = first(b["sys"])
	}
	return in
}

// first is the first line that isn't blank.
func first(lines []string) string {
	for _, l := range lines {
		if s := clean(l, 200); s != "" {
			return s
		}
	}
	return ""
}

// osName reads os-release lines: PRETTY_NAME, else NAME and VERSION.
func osName(lines []string) string {
	kv := map[string]string{}
	for _, l := range lines {
		if k, v, ok := strings.Cut(l, "="); ok {
			kv[strings.TrimSpace(k)] = unquote(strings.TrimSpace(v))
		}
	}
	if s := clean(kv["PRETTY_NAME"], 200); s != "" {
		return s
	}
	return clean(kv["NAME"]+" "+kv["VERSION"], 200)
}

// unquote undoes os-release quoting: "..." with backslash escapes, or '...'.
func unquote(v string) string {
	if len(v) < 2 || v[0] != v[len(v)-1] || v[0] != '"' && v[0] != '\'' {
		return v
	}
	q := v[0]
	v = v[1 : len(v)-1]
	if q == '\'' {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) {
			i++
		}
		b.WriteByte(v[i])
	}
	return b.String()
}

// cpuModel is the value of the first cpuinfo line ("model name\t: Intel(R) ..."), its spaces tidied.
func cpuModel(lines []string) string {
	for _, l := range lines {
		if _, v, ok := strings.Cut(l, ":"); ok {
			if s := clean(strings.Join(strings.Fields(v), " "), 200); s != "" {
				return s
			}
		}
	}
	return ""
}

// ---- small helpers ----

// kib turns KiB into bytes, stopping at the largest number instead of wrapping.
func kib(n uint64) uint64 {
	if n > math.MaxUint64/1024 {
		return math.MaxUint64
	}
	return n * 1024
}

func add(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

func sub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// clean drops control characters (tabs become spaces), trims, and cuts s to at most n bytes.
func clean(s string, n int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s))
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}
