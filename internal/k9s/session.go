package k9s

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/term"
)

type Session struct {
	command      *exec.Cmd
	terminal     *os.File
	terminalFD   int
	originalTerm *term.State
	writer       *lockedWriter
	done         chan error
	userInput    chan []byte
	winch        chan os.Signal
	winchDone    chan struct{}
	restoreOnce  sync.Once
	stopOnce     sync.Once
}

func StartSession(
	ctx context.Context,
	binary string,
	args []string,
	stdin *os.File,
	stdout io.Writer,
	extraEnv map[string]string,
) (*Session, error) {
	path, err := exec.LookPath(binary)
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, path, args...)
	command.Env = mergeEnvironment(os.Environ(), extraEnv)
	terminal, err := pty.Start(command)
	if err != nil {
		return nil, err
	}

	session := &Session{
		command:    command,
		terminal:   terminal,
		writer:     &lockedWriter{writer: terminal},
		done:       make(chan error, 1),
		userInput:  make(chan []byte, 16),
		winch:      make(chan os.Signal, 1),
		winchDone:  make(chan struct{}),
		terminalFD: -1,
	}

	if stdin != nil {
		session.terminalFD = int(stdin.Fd())
		if term.IsTerminal(session.terminalFD) {
			session.originalTerm, err = term.MakeRaw(session.terminalFD)
			if err != nil {
				_ = terminal.Close()
				_ = command.Process.Kill()
				return nil, err
			}
			_ = pty.InheritSize(stdin, terminal)
			signal.Notify(session.winch, syscall.SIGWINCH)
			go func() {
				for {
					select {
					case <-session.winch:
						_ = pty.InheritSize(stdin, terminal)
					case <-session.winchDone:
						return
					}
				}
			}()
		}
		go session.copyUserInput(stdin)
	} else {
		close(session.userInput)
	}

	go func() {
		_, _ = io.Copy(stdout, terminal)
	}()
	go func() {
		err := command.Wait()
		_ = terminal.Close()
		session.restore()
		session.done <- normalizeExitError(err)
		close(session.done)
	}()

	return session, nil
}

func environmentEntries(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(values[key], '\x00') {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]string, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, key+"="+values[key])
	}
	return entries
}

func mergeEnvironment(base []string, overrides map[string]string) []string {
	entries := environmentEntries(overrides)
	if len(entries) == 0 {
		return base
	}
	overridden := make(map[string]bool, len(entries))
	for _, entry := range entries {
		key, _, _ := strings.Cut(entry, "=")
		overridden[key] = true
	}
	merged := make([]string, 0, len(base)+len(entries))
	for _, entry := range base {
		key, _, found := strings.Cut(entry, "=")
		if found && overridden[key] {
			continue
		}
		merged = append(merged, entry)
	}
	return append(merged, entries...)
}

func (s *Session) Inject(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	_, err := s.writer.Write(data)
	return err
}

func (s *Session) Done() <-chan error {
	return s.done
}

func (s *Session) UserInput() <-chan []byte {
	return s.userInput
}

func (s *Session) Stop() {
	s.stopOnce.Do(func() {
		if s.command.Process != nil {
			_ = s.command.Process.Signal(syscall.SIGTERM)
		}
	})
}

func (s *Session) Close() {
	s.Stop()
	_ = s.terminal.Close()
	s.restore()
}

func (s *Session) restore() {
	s.restoreOnce.Do(func() {
		signal.Stop(s.winch)
		close(s.winchDone)
		if s.originalTerm != nil && s.terminalFD >= 0 {
			_ = term.Restore(s.terminalFD, s.originalTerm)
		}
	})
}

func (s *Session) copyUserInput(input io.Reader) {
	defer close(s.userInput)
	buffer := make([]byte, 256)
	for {
		count, err := input.Read(buffer)
		if count > 0 {
			data := append([]byte(nil), buffer[:count]...)
			if _, writeErr := s.writer.Write(data); writeErr != nil {
				return
			}
			select {
			case s.userInput <- data:
			default:
			}
		}
		if err != nil {
			return
		}
	}
}

type lockedWriter struct {
	mu     sync.Mutex
	writer io.Writer
}

func (w *lockedWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writer.Write(data)
}

func normalizeExitError(err error) error {
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.ExitStatus() == 0 {
			return nil
		}
	}
	return err
}
