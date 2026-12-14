package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/portinfo"
)

// runWithInput is runWith with input on stdin.
func runWithInput(t *testing.T, env map[string]string, input string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	env["ANKITOOL_DB"] = t.TempDir() + "/exams.db"
	var out, errb bytes.Buffer
	code = run(context.Background(), args, streams{In: strings.NewReader(input), Out: &out, Err: &errb},
		func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

func skipUnlessLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("port owner lookup is Linux-only")
	}
}

// heldPort listens on 127.0.0.1 in the test process and returns the port.
func heldPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

func urlEnv(port int) map[string]string {
	return map[string]string{"ANKICONNECT_URL": fmt.Sprintf("http://127.0.0.1:%d", port)}
}

func TestPortUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"force without kill", []string{"port", "--force"}, "--force only works together with --kill"},
		{"extra argument", []string{"port", "8765"}, "unexpected argument"},
		{"unknown flag", []string{"port", "--nope"}, "nope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, errOut := runWith(t, nil, tt.args...)
			if code != exitUsage || !strings.Contains(errOut, tt.want) {
				t.Fatalf("code %d, err %q; want %d and %q", code, errOut, exitUsage, tt.want)
			}
		})
	}
}

func TestPortNonLoopback(t *testing.T) {
	for _, args := range [][]string{{"port"}, {"port", "--kill"}} {
		code, out, errOut := runWith(t, map[string]string{"ANKICONNECT_URL": "http://192.0.2.10:9999"}, args...)
		if code != exitError || !strings.Contains(errOut, "only works for a local AnkiConnect") || out != "" {
			t.Errorf("%v: code %d, out %q, err %q", args, code, out, errOut)
		}
	}
}

func TestIsLoopback(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST": true, "127.0.0.1": true, "127.1.2.3": true, "::1": true,
		"192.0.2.10": false, "0.0.0.0": false, "anki.example.com": false, "": false,
	} {
		if got := isLoopback(host); got != want {
			t.Errorf("isLoopback(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestConfirmed(t *testing.T) {
	for in, want := range map[string]bool{
		"y\n": true, "YES\n": true, " yes \n": true, "y": true, //nolint:gocritic // surrounding spaces are the point of this case
		"": false, "\n": false, "n\n": false, "no\n": false, "yep\n": false, "n\ny\n": false,
	} {
		if got := confirmed(strings.NewReader(in)); got != want {
			t.Errorf("confirmed(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPortFree(t *testing.T) {
	skipUnlessLinux(t)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()

	code, out, errOut := runWith(t, urlEnv(port), "port")
	want := fmt.Sprintf("Nothing listens on port %d. Start Anki (with AnkiConnect).", port)
	if code != exitOK || !strings.Contains(out, want) {
		t.Fatalf("code %d, out %q, err %q; want %q", code, out, errOut, want)
	}
}

func TestPortHeldByTestProcess(t *testing.T) {
	skipUnlessLinux(t)
	port := heldPort(t)
	env := urlEnv(port)
	self := fmt.Sprintf("(pid %d, user ", os.Getpid())

	code, out, errOut := runWith(t, env, "port")
	if code != exitOK || !strings.Contains(out, self) || !strings.Contains(out, "This is not Anki") {
		t.Fatalf("show: code %d, out %q, err %q", code, out, errOut)
	}

	for _, answer := range []string{"", "n\n", "no\n", "maybe\n"} {
		code, out, errOut = runWithInput(t, urlEnv(port), answer, "port", "--kill")
		if code != exitOK || !strings.Contains(out, "? [y/N]") || !strings.Contains(out, "Aborted; nothing was stopped.") {
			t.Fatalf("answer %q: code %d, out %q, err %q", answer, code, out, errOut)
		}
	}

	// Saying yes must still never stop the calling process.
	code, _, errOut = runWithInput(t, urlEnv(port), "y\n", "port", "--kill", "--force")
	if code != exitError || !strings.Contains(errOut, "refusing") {
		t.Fatalf("yes: code %d, err %q; want a refusal", code, errOut)
	}
	if owners, err := portinfo.Find(port); err != nil || len(owners) != 1 || owners[0].PID != os.Getpid() {
		t.Fatalf("after refusal: Find = %+v, %v; want the test still holding the port", owners, err)
	}
}

// portHelperEnv selects TestPortHelperProcess's mode in a child process.
const portHelperEnv = "ANKITOOL_PORT_TEST_HELPER"

// TestPortHelperProcess is not a real test. Run as a child by startHelper,
// it listens on 127.0.0.1, prints its URL and lives until stdin closes. In
// mode "anki" it serves a fake AnkiConnect and its command line contains
// "aqt", so it looks like Anki; in mode "plain" it only listens.
func TestPortHelperProcess(t *testing.T) {
	switch os.Getenv(portHelperEnv) {
	case "anki":
		fmt.Println(ankiconnecttest.New(t).URL())
	case "plain":
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("http://%s\n", l.Addr())
	default:
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// startHelper starts TestPortHelperProcess in mode and returns its URL and
// PID. The child is killed, if still running, when the test ends.
func startHelper(t *testing.T, mode string) (url string, pid int) {
	t.Helper()
	args := []string{"-test.run=^TestPortHelperProcess$"}
	if mode == "anki" {
		args = append(args, "--", "fake-aqt")
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), portHelperEnv+"="+mode)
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
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill() // our own child
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("helper: %v", err)
	}
	return strings.TrimSpace(line), cmd.Process.Pid
}

func TestPortHeldByAnki(t *testing.T) {
	skipUnlessLinux(t)
	url, pid := startHelper(t, "anki")
	env := map[string]string{"ANKICONNECT_URL": url}
	port := url[strings.LastIndexByte(url, ':')+1:]

	code, out, errOut := runWith(t, env, "port")
	if code != exitOK || !strings.Contains(out, "(pid "+strconv.Itoa(pid)) || !strings.Contains(out, "AnkiConnect is answering on port "+port) {
		t.Fatalf("show: code %d, out %q, err %q", code, out, errOut)
	}

	code, out, errOut = runWithInput(t, env, "y\n", "port", "--kill")
	if code != exitError || !strings.Contains(errOut, "not stopping Anki") || strings.Contains(out, "[y/N]") {
		t.Fatalf("kill: code %d, out %q, err %q; want a refusal without a prompt", code, out, errOut)
	}
	n, _ := strconv.Atoi(port)
	if owners, err := portinfo.Find(n); err != nil || len(owners) != 1 || owners[0].PID != pid {
		t.Fatalf("after --kill: Find = %+v, %v; want the fake Anki still running", owners, err)
	}
}

func TestPortKillStopsOwnProgram(t *testing.T) {
	skipUnlessLinux(t)
	url, pid := startHelper(t, "plain")
	env := map[string]string{"ANKICONNECT_URL": url}
	port := url[strings.LastIndexByte(url, ':')+1:]

	code, out, errOut := runWithInput(t, env, "yes\n", "port", "--kill")
	if code != exitOK || !strings.Contains(out, fmt.Sprintf("(pid %d)? [y/N]", pid)) ||
		!strings.Contains(out, "Port "+port+" is free. Restart Anki so AnkiConnect can use it.") {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	code, out, _ = runWith(t, env, "port")
	if code != exitOK || !strings.Contains(out, "Nothing listens on port "+port) {
		t.Fatalf("after kill: code %d, out %q", code, out)
	}
}
