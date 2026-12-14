//go:build linux

package portinfo

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeProc is one process in a fake /proc tree.
type fakeProc struct {
	pid     int
	comm    string
	cmdline []string
	uid     int
	fds     []string // fd link targets, e.g. "socket:[41001]"
	noFDDir bool     // fd directory missing, like another user's process
}

// fakeProcRoot writes a fake /proc tree with the given socket tables
// (tcp6 == "" leaves net/tcp6 out) and processes, and returns its root.
func fakeProcRoot(t *testing.T, tcp, tcp6 string, procs ...fakeProc) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("net/tcp", tcp)
	if tcp6 != "" {
		write("net/tcp6", tcp6)
	}
	write("self/comm", "not-a-pid\n") // non-numeric entries are ignored
	for _, p := range procs {
		dir := strconv.Itoa(p.pid)
		write(dir+"/comm", p.comm+"\n")
		cmdline := ""
		if len(p.cmdline) > 0 {
			cmdline = strings.Join(p.cmdline, "\x00") + "\x00"
		}
		write(dir+"/cmdline", cmdline)
		write(dir+"/status", fmt.Sprintf("Name:\t%s\nUmask:\t0022\nState:\tS (sleeping)\nUid:\t%d\t%d\t%d\t%d\n", p.comm, p.uid, p.uid, p.uid, p.uid))
		if p.noFDDir {
			continue
		}
		fdDir := filepath.Join(root, dir, "fd")
		if err := os.MkdirAll(fdDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i, target := range p.fds {
			if err := os.Symlink(target, filepath.Join(fdDir, strconv.Itoa(i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

func TestFindFakeProc(t *testing.T) {
	const noSuchUID = 1<<31 - 7
	procs := []fakeProc{
		{pid: 300, comm: "python3", cmdline: []string{"python3", "-m", "http.server", "8765"}, uid: 1000,
			fds: []string{"/dev/null", "pipe:[7]", "socket:[41001]", "socket:[52001]"}},
		{pid: 42, comm: "kworker", uid: 0, fds: []string{"socket:[41001]"}},
		{pid: 77, comm: "worker", cmdline: []string{"worker"}, uid: noSuchUID, fds: []string{"socket:[52001]"}},
		{pid: 500, comm: "sshd", cmdline: []string{"sshd"}, uid: 0, fds: []string{"socket:[41002]"}},
		{pid: 600, comm: "hidden", uid: 193, noFDDir: true},
		{pid: 700, comm: "other", cmdline: []string{"other"}, uid: 1000, fds: []string{"socket:[99]", "socket:[bad", "anon_inode:[eventfd]"}},
	}

	tests := []struct {
		name    string
		tcp6    string
		port    int
		want    []Owner
		wantErr error
	}{
		{
			name: "ipv4 and ipv6, sorted, deduplicated",
			tcp6: tcp6Table,
			port: 8765,
			want: []Owner{
				{PID: 42, Name: "kworker", Cmdline: "[kworker]", UID: 0, User: "root"},
				{PID: 77, Name: "worker", Cmdline: "worker", UID: noSuchUID, User: strconv.Itoa(noSuchUID)},
				{PID: 300, Name: "python3", Cmdline: "python3 -m http.server 8765", UID: 1000},
			},
		},
		{
			name: "without tcp6",
			port: 22,
			want: []Owner{{PID: 500, Name: "sshd", Cmdline: "sshd", UID: 0, User: "root"}},
		},
		{name: "nothing listens", tcp6: tcp6Table, port: 9999, want: []Owner{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := Inspector{ProcRoot: fakeProcRoot(t, tcp4Table, tt.tcp6, procs...)}
			got, err := in.Find(tt.port)
			if err != nil {
				t.Fatal(err)
			}
			// User names other than root depend on the machine.
			for i := range got {
				if got[i].UID == 1000 {
					got[i].User = ""
				}
			}
			if !slices.Equal(got, tt.want) || got == nil {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestFindHidden(t *testing.T) {
	in := Inspector{ProcRoot: fakeProcRoot(t, tcp4Table, tcp6Table,
		fakeProc{pid: 600, comm: "hidden", uid: 193, noFDDir: true})}
	_, err := in.Find(8765)
	var h *HiddenError
	if !errors.As(err, &h) || !errors.Is(err, ErrHidden) {
		t.Fatalf("err = %v; want *HiddenError", err)
	}
	if h.Port != 8765 || !slices.Equal(h.UIDs, []int{1000, 193}) {
		t.Errorf("got %+v; want port 8765, uids [1000 193]", h)
	}
}

func TestFindNoProc(t *testing.T) {
	in := Inspector{ProcRoot: filepath.Join(t.TempDir(), "missing")}
	if _, err := in.Find(8765); err == nil {
		t.Fatal("want an error for a missing /proc")
	}
}

func TestProcStat(t *testing.T) {
	root := t.TempDir()
	write := func(pid int, content string) {
		t.Helper()
		dir := filepath.Join(root, strconv.Itoa(pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A name with spaces and ')' must not shift the fields.
	write(10, "10 (a) b) (c) S 1 10 10 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 98765 1000 10 18446744073709551615\n")
	write(11, "11 (z) Z 1 11 11 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 555 0 0\n")
	write(12, "12 (short) S 1 2 3\n")
	write(13, "no parenthesis\n")

	in := Inspector{ProcRoot: root}
	tests := []struct {
		pid       int
		wantState byte
		wantStart uint64
		wantErr   bool
	}{
		{10, 'S', 98765, false},
		{11, 'Z', 555, false},
		{12, 0, 0, true},
		{13, 0, 0, true},
		{14, 0, 0, true}, // missing
	}
	for _, tt := range tests {
		state, start, err := in.procStat(tt.pid)
		if (err != nil) != tt.wantErr || state != tt.wantState || start != tt.wantStart {
			t.Errorf("procStat(%d) = %q, %d, %v; want %q, %d, err %v", tt.pid, state, start, err, tt.wantState, tt.wantStart, tt.wantErr)
		}
	}
	if !in.alive(10, 98765) || in.alive(10, 1) || in.alive(11, 555) || in.alive(14, 0) {
		t.Error("alive: want only (10, 98765) alive")
	}
}

// listenPort opens a listener on network/addr in the test process and
// returns its port. It skips the test if the address family is missing.
func listenPort(t *testing.T, network, addr string) int {
	t.Helper()
	l, err := net.Listen(network, addr)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

func TestFindSelf(t *testing.T) {
	for _, tc := range []struct{ network, addr string }{
		{"tcp4", "127.0.0.1:0"},
		{"tcp6", "[::1]:0"},
	} {
		t.Run(tc.network, func(t *testing.T) {
			port := listenPort(t, tc.network, tc.addr)
			owners, err := Find(port)
			if err != nil {
				t.Fatal(err)
			}
			if len(owners) != 1 || owners[0].PID != os.Getpid() {
				t.Fatalf("owners = %+v; want only pid %d", owners, os.Getpid())
			}
			o := owners[0]
			if o.UID != os.Getuid() || o.Name == "" || o.User == "" || !strings.Contains(o.Cmdline, filepath.Base(os.Args[0])) {
				t.Errorf("incomplete owner %+v", o)
			}
		})
	}
}

// helperEnv selects TestHelperProcess's mode in a child process.
const helperEnv = "PORTINFO_TEST_HELPER"

// TestHelperProcess is not a real test: run as a child by startHelper, it
// listens on 127.0.0.1, prints the port, and lives until its stdin closes.
// Mode "ignore-term" ignores SIGTERM.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		return
	}
	if mode == "ignore-term" {
		signal.Ignore(syscall.SIGTERM)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Println(l.Addr().(*net.TCPAddr).Port)
	_, _ = io.Copy(io.Discard, os.Stdin) // returns when the parent goes away
	os.Exit(0)
}

// helper is a child process started by the test.
type helper struct {
	pid  int
	port int
	done chan struct{} // closed once the child has exited and been reaped
}

// exited reports whether the child exits within d.
func (h *helper) exited(d time.Duration) bool {
	select {
	case <-h.done:
		return true
	case <-time.After(d):
		return false
	}
}

// startHelper starts TestHelperProcess in mode as a child process. The
// child is killed, if still running, when the test ends.
func startHelper(t *testing.T, mode string) *helper {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), helperEnv+"="+mode)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &helper{pid: cmd.Process.Pid, done: make(chan struct{})}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("helper: %v", err)
	}
	go func() {
		_ = cmd.Wait()
		close(h.done)
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill() // our own child; a no-op once it has exited
		<-h.done
	})
	h.port, err = strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("helper printed %q", line)
	}
	return h
}

func TestStopTerminates(t *testing.T) {
	h := startHelper(t, "listen")
	owners, err := Find(h.port)
	if err != nil || len(owners) != 1 || owners[0].PID != h.pid {
		t.Fatalf("Find = %+v, %v; want pid %d", owners, err, h.pid)
	}
	if err := Stop(t.Context(), h.pid, h.port, StopOptions{}); err != nil {
		t.Fatal(err)
	}
	if !h.exited(5 * time.Second) {
		t.Fatal("helper still running after Stop")
	}
	if owners, err := Find(h.port); err != nil || len(owners) != 0 {
		t.Errorf("after Stop: Find = %+v, %v; want nothing", owners, err)
	}
}

func TestStopIgnoringSIGTERM(t *testing.T) {
	h := startHelper(t, "ignore-term")

	err := Stop(t.Context(), h.pid, h.port, StopOptions{Timeout: 300 * time.Millisecond})
	if !errors.Is(err, ErrStillRunning) {
		t.Fatalf("Stop without force = %v; want ErrStillRunning", err)
	}
	if h.exited(100 * time.Millisecond) {
		t.Fatal("helper exited although it ignores SIGTERM")
	}

	if err := Stop(t.Context(), h.pid, h.port, StopOptions{Force: true, Timeout: 300 * time.Millisecond}); err != nil {
		t.Fatalf("Stop with force = %v", err)
	}
	if !h.exited(5 * time.Second) {
		t.Fatal("helper still running after SIGKILL")
	}
}

func TestStopRefuses(t *testing.T) {
	selfPort := listenPort(t, "tcp4", "127.0.0.1:0")
	for _, pid := range []int{-5, 0, 1, os.Getpid()} {
		if err := Stop(t.Context(), pid, selfPort, StopOptions{}); !errors.Is(err, ErrRefused) {
			t.Errorf("Stop(pid %d) = %v; want ErrRefused", pid, err)
		}
	}
}

func TestStopNotHolder(t *testing.T) {
	h := startHelper(t, "listen")
	otherPort := listenPort(t, "tcp4", "127.0.0.1:0") // held by the test, not the helper
	if err := Stop(t.Context(), h.pid, otherPort, StopOptions{}); !errors.Is(err, ErrNotHolder) {
		t.Fatalf("Stop = %v; want ErrNotHolder", err)
	}
	if h.exited(100 * time.Millisecond) {
		t.Fatal("helper was signalled although it does not hold the port")
	}
}
