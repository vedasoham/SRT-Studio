package xfer

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"srtstudio/internal/files"
)

// A folder of many small files goes as one tar stream: one round trip instead of several per file.
// It unpacks into a hidden staging folder beside its destination and is moved into place once every
// file's SHA-256 matched, so a half-sent folder never looks finished.

var errStop = errors.New("stopped")

// tarUp sends a folder from this computer: the server runs tar -x into the staging folder.
func (j *job) tarUp(it *item, rules Rules) error {
	dst := j.remote.FS
	stage, err := j.newStage(dst)
	if err != nil {
		return err
	}
	it.stage, it.tarCut = stage, true
	if err := j.streamUp(it, it, stage, rules); err != nil {
		return err
	}
	base := dst.Join(stage, it.dstName)
	if err := j.verify(it.files, rules, func(f *file) string { return relJoin(dst, base, f.rel) },
		func(f *file) (string, error) { return hashFile(dst, relJoin(dst, base, f.rel)) }); err != nil {
		return err
	}
	return j.place(dst, base, it)
}

// streamUp sends part's files (all of it, or what is missing after a drop) as one tar stream that
// the server unpacks into stage.
func (j *job) streamUp(it, part *item, stage string, rules Rules) error {
	local := j.e.Local
	pr, pw := io.Pipe()
	werr := make(chan error, 1)
	ectx, stop := context.WithCancel(j.ctx)
	defer stop()
	go func() {
		err := j.writeTar(pw, local, local.Join(j.spec.SrcDir, it.name), part, rules)
		pw.CloseWithError(err) // nil: the end of the stream
		if err != nil {
			stop() // the server's tar would wait for the rest
		}
		werr <- err
	}()
	xerr := j.remote.Exec(ectx, "tar -x -f - -C "+shq(stage), pr, io.Discard)
	pr.CloseWithError(errStop) // tar may stop early: free the writer
	if err := <-werr; err != nil && !errors.Is(err, errStop) && !errors.Is(err, io.ErrClosedPipe) {
		return err
	}
	if err := j.ctx.Err(); err != nil {
		return err
	}
	if xerr != nil {
		return fmt.Errorf("tar on the server stopped: %v", xerr)
	}
	return nil
}

// arrived lists the files of a tar item that are whole in its staging folder: one listing per
// folder, not one question per file.
func (j *job) arrived(f files.FS, base string, it *item) map[string]bool {
	sizes := map[string]int64{}
	for _, d := range append([]string{""}, it.dirs...) {
		es, err := f.List(relJoin(f, base, d))
		if err != nil {
			continue
		}
		for _, e := range es {
			if !e.Dir && !e.Link {
				sizes[path.Join(d, e.Name)] = e.Size
			}
		}
	}
	whole := map[string]bool{}
	for _, x := range it.files {
		if sz, ok := sizes[x.rel]; ok && sz == x.size {
			whole[x.rel] = true
		}
	}
	return whole
}

// tarUpAgain goes on with a folder whose tar stream was cut by a drop: what arrived whole in the
// staging folder stays; the rest goes as a new, smaller tar stream. All of it is checked at the end.
func (j *job) tarUpAgain(it *item, rules Rules) error {
	local, dst := j.e.Local, j.remote.FS
	j.stage, j.stageMade = it.stage, true
	base := dst.Join(it.stage, it.dstName)
	root := local.Join(j.spec.SrcDir, it.name)
	whole := j.arrived(dst, base, it)
	rest := *it
	rest.files = nil
	for _, f := range it.files {
		if !whole[f.rel] {
			f.sum = ""
			rest.files = append(rest.files, f)
			continue
		}
		if f.sum == "" {
			sum, err := hashFile(local, relJoin(local, root, f.rel))
			if err != nil {
				return fmt.Errorf("%s: %s", path.Join(it.name, f.rel), files.Plain(err))
			}
			f.sum = sum
		}
		j.add(f.size)
		j.set(func(s *Status) { s.Files++ })
	}
	if len(rest.files) > 0 {
		if err := j.streamUp(it, &rest, it.stage, rules); err != nil {
			return err
		}
	}
	if err := j.verify(it.files, rules, func(f *file) string { return relJoin(dst, base, f.rel) },
		func(f *file) (string, error) { return hashFile(dst, relJoin(dst, base, f.rel)) }); err != nil {
		return err
	}
	return j.place(dst, base, it)
}

// tarDownAgain goes on with a folder whose tar stream was cut: what arrived whole stays, and the
// rest comes file by file into the same staging folder. All of it is checked at the end.
func (j *job) tarDownAgain(it *item, rules Rules) error {
	local, src := j.e.Local, j.remote.FS
	j.stage, j.stageMade = it.stage, true
	base := local.Join(it.stage, it.dstName)
	srcBase := src.Join(j.spec.SrcDir, it.name)
	whole := j.arrived(local, base, it)
	var rest []*file
	for _, f := range it.files {
		if whole[f.rel] {
			sum, err := hashFile(local, relJoin(local, base, f.rel))
			if err != nil {
				return err
			}
			f.sum = sum
			j.add(f.size)
			j.set(func(s *Status) { s.Files++ })
			continue
		}
		f.part, f.started, f.made = relJoin(local, base, f.rel), false, true // in its own staging folder
		rest = append(rest, f)
	}
	for _, d := range append([]string{""}, it.dirs...) {
		if err := local.MkdirAll(relJoin(local, base, d)); err != nil {
			return err
		}
	}
	for start := 0; start < len(rest); start += 256 {
		if err := j.copyGroup(it, rest[start:min(start+256, len(rest))], src, local, srcBase, rules); err != nil {
			return err
		}
	}
	if err := j.verify(it.files, rules, func(f *file) string { return relJoin(src, srcBase, f.rel) },
		func(f *file) (string, error) { return f.sum, nil }); err != nil {
		return err
	}
	return j.place(local, base, it)
}

// writeTar writes the item's folders and files, hashing each file as it goes.
func (j *job) writeTar(w io.Writer, local files.FS, root string, it *item, rules Rules) error {
	tw := tar.NewWriter(w)
	pw := &progressWriter{j: j, ctx: j.ctx, w: io.Discard, h: io.Discard, limit: rules.Limit, start: time.Now()}
	now := time.Now()
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: it.dstName + "/", Mode: 0o755, ModTime: now}); err != nil {
		return err
	}
	for _, d := range it.dirs {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: path.Join(it.dstName, d) + "/", Mode: 0o755, ModTime: now}); err != nil {
			return err
		}
	}
	for _, f := range it.files {
		if err := j.gate(); err != nil {
			return err
		}
		j.set(func(s *Status) { s.Current = f.rel })
		p := relJoin(local, root, f.rel)
		in, err := local.Open(p)
		if err != nil {
			return fmt.Errorf("%s: %s", path.Join(it.name, f.rel), files.Plain(err))
		}
		hdr := &tar.Header{Typeflag: tar.TypeReg, Name: path.Join(it.dstName, f.rel), Size: f.size,
			Mode: int64(f.perm | 0o200), ModTime: f.mtime}
		if err := tw.WriteHeader(hdr); err != nil {
			in.Close()
			return err
		}
		h := sha256.New()
		n, err := io.CopyN(tw, io.TeeReader(&progressReader{pw: pw, r: in}, h), f.size)
		more := 0
		if err == nil {
			more, _ = in.Read(make([]byte, 1)) // the stream holds the listed size: a file that grew isn't whole
		}
		in.Close()
		if err != nil {
			if n < f.size && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
				return fmt.Errorf("%s got shorter while it was being sent. Send it again.", path.Join(it.name, f.rel))
			}
			return err
		}
		if e, serr := local.Stat(p); more > 0 || (serr == nil && (e.Size != f.size || e.MTime != f.mtime.UnixMilli())) {
			return fmt.Errorf("%s changed while it was being sent. Send it again.", path.Join(it.name, f.rel))
		}
		f.sum = hex.EncodeToString(h.Sum(nil))
		j.set(func(s *Status) { s.Files++ })
	}
	return tw.Close()
}

// tarDown fetches a folder: the server runs tar -c, and this side unpacks it into the staging
// folder. Every name in the stream is checked: nothing can land outside the staging folder.
func (j *job) tarDown(it *item, rules Rules) error {
	local := j.e.Local
	stage, err := j.newStage(local)
	if err != nil {
		return err
	}
	it.stage, it.tarCut = stage, true
	base := local.Join(stage, it.dstName)
	if err := local.Mkdir(base); err != nil {
		return err
	}
	pr, pw := io.Pipe()
	xerr := make(chan error, 1)
	ectx, stop := context.WithCancel(j.ctx)
	defer stop()
	go func() {
		err := j.remote.Exec(ectx, "tar -c -f - -C "+shq(j.spec.SrcDir)+" "+shq("./"+it.name), nil, pw)
		pw.CloseWithError(err)
		xerr <- err
	}()
	got, rerr := j.readTar(pr, local, base, it, rules)
	if rerr != nil {
		stop() // the server's tar would wait for a reader
	} else {
		_, _ = io.Copy(io.Discard, pr) // tar pads its end: let it finish
	}
	pr.CloseWithError(errStop)
	err = <-xerr
	if rerr != nil {
		return rerr
	}
	if err := j.ctx.Err(); err != nil {
		return err
	}
	if err != nil {
		return fmt.Errorf("tar on the server stopped: %v", err)
	}
	arrived := make(map[string]bool, len(got))
	for _, f := range got {
		arrived[f.rel] = true
	}
	for _, f := range it.files {
		if !arrived[f.rel] {
			return fmt.Errorf("%s was in the folder but didn't come in the tar stream (removed meanwhile?). Nothing was placed.", path.Join(it.name, f.rel))
		}
	}
	srcBase := j.remote.FS.Join(j.spec.SrcDir, it.name)
	if err := j.verify(got, rules, func(f *file) string { return relJoin(j.remote.FS, srcBase, f.rel) },
		func(f *file) (string, error) { return f.sum, nil }); err != nil {
		return err
	}
	return j.place(local, base, it)
}

func (j *job) readTar(r io.Reader, local files.FS, base string, it *item, rules Rules) ([]*file, error) {
	tr := tar.NewReader(r)
	pw := &progressWriter{j: j, ctx: j.ctx, limit: rules.Limit, start: time.Now()}
	var got []*file
	skipped := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if j.ctx.Err() != nil {
				return nil, j.ctx.Err()
			}
			return nil, fmt.Errorf("The tar stream from the server broke: %v", err)
		}
		rel, ok := tarRel(hdr.Name, it.name)
		if !ok {
			return nil, fmt.Errorf("The server sent an unexpected name in the tar stream (%q). Nothing was placed.", hdr.Name)
		}
		dest := relJoin(local, base, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if rel != "" {
				if err := local.MkdirAll(dest); err != nil {
					return nil, err
				}
			}
		case tar.TypeReg:
			if rel == "" {
				return nil, fmt.Errorf("The server sent %s as a file, not a folder.", it.name)
			}
			if err := local.MkdirAll(local.Dir(dest)); err != nil {
				return nil, err
			}
			j.set(func(s *Status) { s.Current = rel })
			out, err := local.Create(dest)
			if err != nil {
				return nil, err
			}
			h := sha256.New()
			pw.w, pw.h = out, h
			n, err := io.Copy(pw, tr)
			cerr := out.Close()
			if err == nil {
				err = cerr
			}
			if err != nil {
				return nil, err
			}
			_ = local.Chmod(dest, fs.FileMode(hdr.Mode)&0o777|0o200)
			_ = local.Chtimes(dest, hdr.ModTime)
			got = append(got, &file{rel: rel, size: n, sum: hex.EncodeToString(h.Sum(nil))})
			j.set(func(s *Status) { s.Files++ })
		case tar.TypeLink:
			// a second name of a file sent earlier in the stream: here it becomes a copy
			from, ok := tarRel(hdr.Linkname, it.name)
			if !ok || from == "" {
				return nil, fmt.Errorf("The server sent an unexpected link in the tar stream (%q). Nothing was placed.", hdr.Linkname)
			}
			sum, n, err := copyLocal(local, relJoin(local, base, from), dest)
			if err != nil {
				return nil, err
			}
			got = append(got, &file{rel: rel, size: n, sum: sum})
			j.add(n)
			j.set(func(s *Status) { s.Files++ })
		case tar.TypeSymlink:
			// left out, and counted already when the folder was listed
		default:
			skipped++ // devices, pipes: left out
		}
	}
	if skipped > 0 {
		j.set(func(s *Status) { s.Skipped += skipped })
	}
	return got, nil
}

// tarRel turns a name from the stream ("./name/a/b") into a path inside the item ("a/b"), or says
// it doesn't belong there (absolute, "..", another item).
func tarRel(name, item string) (string, bool) {
	n := strings.TrimPrefix(name, "./")
	if n == "" || strings.HasPrefix(n, "/") || strings.Contains(n, "\\") {
		return "", false
	}
	clean := path.Clean(n)
	for _, part := range strings.Split(clean, "/") {
		if part == ".." {
			return "", false
		}
	}
	if clean == item {
		return "", true
	}
	if !strings.HasPrefix(clean, item+"/") {
		return "", false
	}
	return clean[len(item)+1:], true
}

// place moves a checked folder from the staging folder to its real place, then removes the (now
// empty) staging folder.
func (j *job) place(f files.FS, base string, it *item) error {
	j.set(func(s *Status) { s.Phase = "finishing" })
	final := f.Join(j.spec.DstDir, it.dstName)
	if err := f.Rename(base, final); err != nil {
		if !errors.Is(err, files.ErrExists) {
			return fmt.Errorf("%s: %s", it.dstName, files.Plain(err))
		}
		// something took the name meanwhile: keep both
		name, nerr := files.FreeName(f, j.spec.DstDir, it.dstName)
		if nerr != nil {
			return nerr
		}
		if err := f.Rename(base, f.Join(j.spec.DstDir, name)); err != nil {
			return fmt.Errorf("%s: %s", name, files.Plain(err))
		}
		it.dstName = name
		j.named(it)
	}
	for _, x := range it.files {
		x.done = true
	}
	if err := f.Remove(j.stage); err == nil {
		j.stageMade = false
	}
	return nil
}

// copyLocal copies a file on this computer and hashes it.
func copyLocal(f files.FS, from, to string) (string, int64, error) {
	in, err := f.Open(from)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	if err := f.MkdirAll(f.Dir(to)); err != nil {
		return "", 0, err
	}
	out, err := f.Create(to)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return hex.EncodeToString(h.Sum(nil)), n, err
}
