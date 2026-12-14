// Package portinfo finds the local process that listens on a TCP port and,
// on request, stops it.
//
// It exists for one question: "AnkiConnect cannot bind its port, so who has
// it?". Finding the owner reads /proc and works on Linux only; elsewhere
// every function returns ErrUnsupported.
//
// Stopping a process is deliberately narrow. Stop refuses PID 1 and below,
// the calling process, and processes of other users; it re-checks that the
// PID still holds the port right before signalling, so a recycled PID is
// never hit; and it sends SIGKILL only when asked to.
package portinfo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Errors returned by this package. Check them with errors.Is.
var (
	// ErrUnsupported means the platform is not supported (only Linux is).
	ErrUnsupported = errors.New("portinfo: not supported on this platform")
	// ErrHidden means a socket listens on the port, but no visible process
	// holds it: it belongs to another user or to root. The concrete error
	// is a *HiddenError.
	ErrHidden = errors.New("portinfo: the port's owner is not visible")
	// ErrRefused means Stop declined to signal the process: PID 1 or below,
	// the calling process, or another user's process.
	ErrRefused = errors.New("portinfo: refusing to stop process")
	// ErrNotHolder means the PID no longer listens on the port, so it was
	// not signalled. The process may have exited, or the PID been reused.
	ErrNotHolder = errors.New("portinfo: process does not hold the port")
	// ErrStillRunning means the process survived SIGTERM for the whole
	// timeout and force was not set.
	ErrStillRunning = errors.New("portinfo: process still running after SIGTERM")
)

// DefaultStopTimeout is how long Stop waits for a process to exit after
// each signal when StopOptions.Timeout is zero.
const DefaultStopTimeout = 5 * time.Second

// pollInterval is how often Stop checks whether the process has exited.
const pollInterval = 50 * time.Millisecond

// Owner describes a process that listens on a port.
type Owner struct {
	// PID is the process ID.
	PID int
	// Name is the short process name (Linux: /proc/PID/comm, at most 15
	// bytes).
	Name string
	// Cmdline is the full command line, arguments joined by spaces. It is
	// "[Name]" for processes without one, such as kernel threads.
	Cmdline string
	// UID is the real user ID of the process.
	UID int
	// User is the user name for UID, or UID as a decimal string if the
	// name cannot be resolved.
	User string
}

// HiddenError reports listening sockets whose owning process is not
// visible to the caller. It matches ErrHidden with errors.Is.
type HiddenError struct {
	// Port is the TCP port that was looked up.
	Port int
	// UIDs are the distinct socket owner user IDs from the kernel's socket
	// table, in the order found.
	UIDs []int
}

// Error implements error.
func (e *HiddenError) Error() string {
	ids := make([]string, len(e.UIDs))
	for i, u := range e.UIDs {
		ids[i] = strconv.Itoa(u)
	}
	return fmt.Sprintf("%v: port %d is held by uid %s", ErrHidden, e.Port, strings.Join(ids, ", "))
}

// Unwrap returns ErrHidden, so errors.Is(err, ErrHidden) holds.
func (e *HiddenError) Unwrap() error { return ErrHidden }

// StopOptions controls Stop.
type StopOptions struct {
	// Force sends SIGKILL if the process is still running Timeout after
	// SIGTERM. Without it Stop returns ErrStillRunning instead.
	Force bool
	// Timeout is how long to wait for the process to exit after each
	// signal. Zero means DefaultStopTimeout.
	Timeout time.Duration
}

// Inspector looks up and stops port owners. The zero value reads the real
// /proc and is ready to use.
type Inspector struct {
	// ProcRoot is the procfs mount point. Empty means "/proc". Tests point
	// it at a fake tree.
	ProcRoot string
}

func (in Inspector) procRoot() string {
	if in.ProcRoot == "" {
		return "/proc"
	}
	return in.ProcRoot
}

// Find returns the processes that listen on TCP port (IPv4 or IPv6), each
// at most once, ordered by PID. It returns an empty slice and no error if
// nothing listens, and a *HiddenError if sockets listen but none of their
// owners is visible.
func (in Inspector) Find(port int) ([]Owner, error) {
	if err := checkPort(port); err != nil {
		return nil, err
	}
	return in.find(port)
}

// Stop asks process pid, which must listen on TCP port, to exit: SIGTERM,
// then, if opts.Force is set and it is still running after the timeout,
// SIGKILL. It returns nil once the process is gone.
//
// Stop refuses (ErrRefused) PID 1 and below, the calling process, and
// processes whose real user ID differs from the caller's. Just before
// signalling it checks that pid still holds port (ErrNotHolder otherwise).
// Cancelling ctx stops the wait, not the signal already sent.
func (in Inspector) Stop(ctx context.Context, pid, port int, opts StopOptions) error {
	if err := checkPort(port); err != nil {
		return err
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultStopTimeout
	}
	return in.stop(ctx, pid, port, opts)
}

// Find is Inspector{}.Find: it reads the real /proc.
func Find(port int) ([]Owner, error) { return Inspector{}.Find(port) }

// Stop is Inspector{}.Stop: it reads the real /proc.
func Stop(ctx context.Context, pid, port int, opts StopOptions) error {
	return Inspector{}.Stop(ctx, pid, port, opts)
}

// IsAnki reports whether o looks like Anki desktop: its name or command line
// contains "anki" or "aqt" (Anki's Python package), ignoring case.
// Occurrences of "ankitool" are ignored first, so ankitool itself does not
// count as Anki.
func IsAnki(o Owner) bool {
	s := strings.ToLower(o.Name + " " + o.Cmdline)
	s = strings.ReplaceAll(s, "ankitool", "")
	return strings.Contains(s, "anki") || strings.Contains(s, "aqt")
}

func checkPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("portinfo: invalid port %d", port)
	}
	return nil
}

// socket is one listening entry of a kernel TCP table.
type socket struct {
	inode uint64
	uid   int
}

// tcpListen is the kernel's TCP_LISTEN state in /proc/net/tcp{,6}.
const tcpListen = "0A"

// parseListeners reads a /proc/net/tcp or /proc/net/tcp6 table and returns
// the sockets in LISTEN state bound to port. The header line, lines in other
// states and malformed lines are skipped; only read errors are returned.
func parseListeners(r io.Reader, port int) ([]socket, error) {
	var out []socket
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		// sl local rem st tx:rx tr:when retrnsmt uid timeout inode ...
		f := strings.Fields(sc.Text())
		if len(f) < 10 || f[3] != tcpListen {
			continue
		}
		i := strings.LastIndexByte(f[1], ':')
		if i < 0 {
			continue
		}
		p, err := strconv.ParseUint(f[1][i+1:], 16, 16)
		if err != nil || int(p) != port {
			continue
		}
		uid, err := strconv.Atoi(f[7])
		if err != nil {
			continue
		}
		inode, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil || inode == 0 {
			continue
		}
		out = append(out, socket{inode: inode, uid: uid})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("portinfo: read socket table: %w", err)
	}
	return out, nil
}
