package xfer

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

// SSHExec runs commands in new sessions of an SSH connection (the server's one connection).
func SSHExec(cl *ssh.Client) ExecFunc {
	return func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		s, err := cl.NewSession()
		if err != nil {
			return err
		}
		defer s.Close()
		errs := &tailBuf{max: 2048}
		s.Stdin, s.Stdout, s.Stderr = stdin, stdout, errs
		if stdout == nil {
			s.Stdout = io.Discard
		}
		done := make(chan error, 1)
		go func() { done <- s.Run(cmd) }()
		select {
		case err = <-done:
		case <-ctx.Done():
			_ = s.Signal(ssh.SIGTERM)
			s.Close()
			<-done
			return ctx.Err()
		}
		if err != nil {
			if msg := strings.TrimSpace(errs.String()); msg != "" {
				return fmt.Errorf("%w: %s", err, msg) // "Process exited with status 2: tar: …"
			}
		}
		return err
	}
}

// tailBuf keeps the last bytes written to it.
type tailBuf struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuf) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}
