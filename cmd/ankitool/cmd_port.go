package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/user"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/aleemkin/ankitool/internal/config"
	"github.com/aleemkin/ankitool/internal/portinfo"
)

// runPort shows which program holds AnkiConnect's port and, with --kill,
// stops it after asking. It is CLI-only by design: stopping processes must
// never be reachable from the MCP server.
func runPort(ctx context.Context, a *app, args []string) error {
	fs := newFlags(a, "port", "[--kill [--force]]")
	kill := fs.Bool("kill", false, "stop the program holding the port, after asking (never Anki, never another user's program)")
	force := fs.Bool("force", false, "with --kill: send SIGKILL if the program is still running 5 s after SIGTERM")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *force && !*kill {
		return usagef("port: --force only works together with --kill")
	}

	port, err := config.Port(a.cfg.AnkiURL)
	if err != nil {
		return err
	}
	if host := urlHost(a.cfg.AnkiURL); !isLoopback(host) {
		return fmt.Errorf("port: %s points to %s; the port check only works for a local AnkiConnect (localhost, 127.0.0.1 or ::1)",
			config.EnvURL, host)
	}

	out := a.io.Out
	owners, err := portinfo.Find(port)
	var hidden *portinfo.HiddenError
	switch {
	case errors.Is(err, portinfo.ErrUnsupported):
		return fmt.Errorf("port: finding the program on a port works on Linux only; try: %s", portCommand(port))
	case errors.As(err, &hidden):
		if slices.Contains(hidden.UIDs, os.Getuid()) {
			fmt.Fprintf(out, "Something listens on port %d, but ankitool cannot see which program it is (it may run in a container or sandbox).\n", port)
		} else {
			fmt.Fprintf(out, "Something listens on port %d, but it belongs to another user (%s), so ankitool cannot see which program it is.\n",
				port, userNames(hidden.UIDs))
		}
		fmt.Fprintf(out, "To see it: sudo ss -ltnp 'sport = :%d'\n", port)
		if *kill {
			return errors.New("port: not stopping a program ankitool cannot see; ankitool never asks for more privileges")
		}
		return nil
	case err != nil:
		return fmt.Errorf("port: %w", err)
	case len(owners) == 0:
		fmt.Fprintf(out, "Nothing listens on port %d. Start Anki (with AnkiConnect).\n", port)
		return nil
	}

	fmt.Fprintf(out, "Port %d is held by:\n", port)
	for _, o := range owners {
		fmt.Fprintf(out, "  %s (pid %d, user %s)\n    %s\n", o.Name, o.PID, o.User, o.Cmdline)
	}
	for _, o := range owners {
		if portinfo.IsAnki(o) {
			return a.reportAnki(ctx, port, *kill)
		}
	}
	if !*kill {
		fmt.Fprintf(out, "\nThis is not Anki, so AnkiConnect cannot use port %d.\n", port)
		fmt.Fprintln(out, "Stop it with `ankitool port --kill`, or move AnkiConnect to another port (see docs/port.md).")
		return nil
	}
	return a.stopPortOwner(ctx, owners, port, *force)
}

// reportAnki says whether AnkiConnect answers when Anki holds the port.
func (a *app) reportAnki(ctx context.Context, port int, kill bool) error {
	out := a.io.Out
	if err := a.anki().Check(ctx); err != nil {
		fmt.Fprintf(out, "\nThis looks like Anki, but AnkiConnect is not answering on port %d: %v\n", port, err)
	} else {
		fmt.Fprintf(out, "\nAnkiConnect is answering on port %d.\n", port)
	}
	if kill {
		return errors.New("port: not stopping Anki; close it from its own window")
	}
	return nil
}

// stopPortOwner asks for confirmation and stops the single process in
// owners, which must belong to the current user.
func (a *app) stopPortOwner(ctx context.Context, owners []portinfo.Owner, port int, force bool) error {
	out := a.io.Out
	if len(owners) > 1 {
		return fmt.Errorf("port: %d processes hold port %d; stop the right one yourself", len(owners), port)
	}
	o := owners[0]
	if o.UID != os.Getuid() {
		return fmt.Errorf("port: %s (pid %d) belongs to user %s; ankitool only stops your own programs", o.Name, o.PID, o.User)
	}

	fmt.Fprintf(out, "\nThis will send SIGTERM to %s (pid %d)", o.Name, o.PID)
	if force {
		fmt.Fprintf(out, ", then SIGKILL if it is still running after %v", portinfo.DefaultStopTimeout)
	}
	fmt.Fprintf(out, ".\nStop %s (pid %d)? [y/N] ", o.Name, o.PID)
	if !confirmed(a.io.In) {
		fmt.Fprintln(out, "\nAborted; nothing was stopped.")
		return nil
	}

	err := portinfo.Stop(ctx, o.PID, port, portinfo.StopOptions{Force: force})
	switch {
	case errors.Is(err, portinfo.ErrStillRunning):
		return fmt.Errorf("port: %s (pid %d) ignored SIGTERM; rerun with --kill --force to send SIGKILL: %w", o.Name, o.PID, err)
	case errors.Is(err, portinfo.ErrNotHolder):
		return fmt.Errorf("port: pid %d no longer holds port %d, so nothing was stopped; run `ankitool port` again: %w", o.PID, port, err)
	case err != nil:
		return fmt.Errorf("port: %w", err)
	}

	if after, err := portinfo.Find(port); err != nil || len(after) > 0 {
		return fmt.Errorf("port: stopped %s (pid %d), but port %d is still in use; run `ankitool port` again", o.Name, o.PID, port)
	}
	fmt.Fprintf(out, "Port %d is free. Restart Anki so AnkiConnect can use it.\n", port)
	return nil
}

// confirmed reads one line from r and reports whether it is "y" or "yes".
func confirmed(r io.Reader) bool {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// urlHost returns the host of a URL already validated by config.Port.
func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// isLoopback reports whether host names this machine's loopback interface.
func isLoopback(host string) bool {
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// userNames resolves UIDs to "name" or the number if unknown.
func userNames(uids []int) string {
	names := make([]string, len(uids))
	for i, uid := range uids {
		names[i] = strconv.Itoa(uid)
		if u, err := user.LookupId(names[i]); err == nil {
			names[i] = u.Username
		}
	}
	return strings.Join(names, ", ")
}

// portCommand is a platform tool that shows who listens on port.
func portCommand(port int) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("netstat -ano | findstr :%d", port)
	}
	return fmt.Sprintf("lsof -nP -iTCP:%d -sTCP:LISTEN", port)
}
