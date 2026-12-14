//go:build linux

package portinfo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// find implements Inspector.Find by reading /proc/net/tcp{,6} for LISTEN
// sockets on port and /proc/PID/fd for the processes holding them.
func (in Inspector) find(port int) ([]Owner, error) {
	root := in.procRoot()
	var socks []socket
	for _, table := range []string{"net/tcp", "net/tcp6"} {
		f, err := os.Open(filepath.Join(root, table))
		if table == "net/tcp6" && errors.Is(err, fs.ErrNotExist) {
			continue // missing when IPv6 is disabled
		}
		if err != nil {
			return nil, fmt.Errorf("portinfo: %w", err)
		}
		s, err := parseListeners(f, port)
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		socks = append(socks, s...)
	}
	if len(socks) == 0 {
		return []Owner{}, nil
	}

	inodes := make(map[uint64]bool, len(socks))
	for _, s := range socks {
		inodes[s.inode] = true
	}
	names := map[int]string{}
	var owners []Owner
	for _, pid := range in.pidsHolding(inodes) {
		o, err := in.owner(pid, names)
		if err != nil {
			continue // exited meanwhile
		}
		owners = append(owners, o)
	}
	if len(owners) == 0 {
		h := &HiddenError{Port: port}
		for _, s := range socks {
			if !slices.Contains(h.UIDs, s.uid) {
				h.UIDs = append(h.UIDs, s.uid)
			}
		}
		return nil, h
	}
	return owners, nil
}

// pidsHolding returns, in ascending order, the PIDs with an open file
// descriptor on any of the socket inodes. Processes whose fd directory is
// unreadable (other users' processes, unless running as root) are skipped.
func (in Inspector) pidsHolding(inodes map[uint64]bool) []int {
	root := in.procRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join(root, e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if inode, ok := socketInode(target); ok && inodes[inode] {
				pids = append(pids, pid)
				break
			}
		}
	}
	slices.Sort(pids)
	return pids
}

// socketInode parses an fd link target of the form "socket:[12345]".
func socketInode(target string) (uint64, bool) {
	s, ok := strings.CutPrefix(target, "socket:[")
	if !ok {
		return 0, false
	}
	s, ok = strings.CutSuffix(s, "]")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}

// owner reads a process's name, command line and real user. names caches
// UID to user name lookups.
func (in Inspector) owner(pid int, names map[int]string) (Owner, error) {
	dir := filepath.Join(in.procRoot(), strconv.Itoa(pid))
	comm, err := os.ReadFile(filepath.Join(dir, "comm"))
	if err != nil {
		return Owner{}, fmt.Errorf("portinfo: %w", err)
	}
	o := Owner{PID: pid, Name: strings.TrimSuffix(string(comm), "\n")}

	raw, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return Owner{}, fmt.Errorf("portinfo: %w", err)
	}
	o.Cmdline = joinCmdline(raw)
	if o.Cmdline == "" {
		o.Cmdline = "[" + o.Name + "]"
	}

	o.UID, err = realUID(filepath.Join(dir, "status"))
	if err != nil {
		return Owner{}, err
	}
	name, ok := names[o.UID]
	if !ok {
		name = strconv.Itoa(o.UID)
		if u, err := user.LookupId(name); err == nil {
			name = u.Username
		}
		names[o.UID] = name
	}
	o.User = name
	return o, nil
}

// joinCmdline turns NUL-separated /proc/PID/cmdline bytes into one line.
func joinCmdline(raw []byte) string {
	raw = bytes.TrimRight(raw, "\x00")
	return string(bytes.ReplaceAll(raw, []byte{0}, []byte{' '}))
}

// realUID reads the real user ID from a /proc/PID/status file.
func realUID(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("portinfo: %w", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		rest, ok := strings.CutPrefix(sc.Text(), "Uid:")
		if !ok {
			continue
		}
		ids := strings.Fields(rest)
		if len(ids) == 0 {
			break
		}
		uid, err := strconv.Atoi(ids[0])
		if err != nil {
			return 0, fmt.Errorf("portinfo: %s: bad Uid line: %w", path, err)
		}
		return uid, nil
	}
	if err := sc.Err(); err != nil {
		return 0, fmt.Errorf("portinfo: %w", err)
	}
	return 0, fmt.Errorf("portinfo: %s: no Uid line", path)
}

// procStat returns a process's state letter and start time (field 22 of
// /proc/PID/stat, in clock ticks since boot). The pair (PID, start time)
// identifies a process even across PID reuse.
func (in Inspector) procStat(pid int) (state byte, start uint64, err error) {
	raw, err := os.ReadFile(filepath.Join(in.procRoot(), strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, 0, fmt.Errorf("portinfo: %w", err)
	}
	// The command name in parentheses may contain spaces and ')'; the
	// fixed fields start after the last ')'.
	i := bytes.LastIndexByte(raw, ')')
	if i < 0 {
		return 0, 0, fmt.Errorf("portinfo: pid %d: malformed stat", pid)
	}
	f := strings.Fields(string(raw[i+1:]))
	if len(f) < 20 || len(f[0]) != 1 {
		return 0, 0, fmt.Errorf("portinfo: pid %d: malformed stat", pid)
	}
	start, err = strconv.ParseUint(f[19], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("portinfo: pid %d: malformed stat: %w", pid, err)
	}
	return f[0][0], start, nil
}

// holder returns pid's Owner entry if pid currently listens on port.
func (in Inspector) holder(pid, port int) (Owner, error) {
	owners, err := in.find(port)
	if err != nil && !errors.Is(err, ErrHidden) {
		return Owner{}, err
	}
	for _, o := range owners {
		if o.PID == pid {
			return o, nil
		}
	}
	return Owner{}, fmt.Errorf("%w: pid %d, port %d", ErrNotHolder, pid, port)
}

// stop implements Inspector.Stop.
func (in Inspector) stop(ctx context.Context, pid, port int, opts StopOptions) error {
	if pid <= 1 {
		return fmt.Errorf("%w: pid %d", ErrRefused, pid)
	}
	if pid == os.Getpid() {
		return fmt.Errorf("%w: pid %d is this process", ErrRefused, pid)
	}
	// Take a handle first: on Linux 5.3+ it is a pidfd, so the signals
	// below reach this exact process, never a later one that reuses the
	// PID. The checks that follow then vouch for the handle's process.
	p, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("portinfo: pid %d: %w", pid, err)
	}
	defer func() { _ = p.Release() }()

	o, err := in.holder(pid, port)
	if err != nil {
		return err
	}
	if o.UID != os.Getuid() {
		return fmt.Errorf("%w: pid %d belongs to %s", ErrRefused, pid, o.User)
	}
	_, start, err := in.procStat(pid)
	if err != nil {
		return fmt.Errorf("%w: pid %d: %w", ErrNotHolder, pid, err)
	}

	if err := p.Signal(syscall.SIGTERM); err != nil {
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return fmt.Errorf("portinfo: send SIGTERM to pid %d: %w", pid, err)
	}
	gone, err := in.waitExit(ctx, pid, start, opts.Timeout)
	if err != nil || gone {
		return err
	}
	if !opts.Force {
		return fmt.Errorf("%w: pid %d, waited %v", ErrStillRunning, pid, opts.Timeout)
	}

	if err := p.Kill(); err != nil {
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return fmt.Errorf("portinfo: send SIGKILL to pid %d: %w", pid, err)
	}
	gone, err = in.waitExit(ctx, pid, start, opts.Timeout)
	if err != nil {
		return err
	}
	if !gone {
		return fmt.Errorf("portinfo: pid %d still running after SIGKILL", pid)
	}
	return nil
}

// waitExit polls until the process (pid, start) has exited or become a
// zombie, the timeout passes (false, nil) or ctx is done.
func (in Inspector) waitExit(ctx context.Context, pid int, start uint64, timeout time.Duration) (bool, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		if !in.alive(pid, start) {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, fmt.Errorf("portinfo: waiting for pid %d: %w", pid, ctx.Err())
		case <-deadline.C:
			return !in.alive(pid, start), nil
		case <-tick.C:
		}
	}
}

// alive reports whether the process (pid, start) still runs. A zombie has
// released its sockets and counts as exited.
func (in Inspector) alive(pid int, start uint64) bool {
	state, st, err := in.procStat(pid)
	if err != nil || st != start {
		return false
	}
	return state != 'Z' && state != 'X'
}
