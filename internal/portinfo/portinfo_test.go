package portinfo

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// tcp4Table is /proc/net/tcp text: two listeners on 8765 (0x223D), one on
// another port, an established connection on 8765 and broken lines.
const tcp4Table = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:223D 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41001 1 0000000000000000 100 0 0 10 0
   1: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 41002 1 0000000000000000 100 0 0 10 0
   2: 0100007F:223D 0100007F:9C40 01 00000000:00000000 00:00000000 00000000  1000        0 41003 1 0000000000000000 20 4 30 10 -1
   3: 00000000:223D 00000000:0000 0A 00000000:00000000 00:00000000 00000000   193        0 41004 1 0000000000000000 100 0 0 10 0
   4: garbage
   5: 0100007F:ZZZZ 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41005 1 0000000000000000 100 0 0 10 0
   6: 0100007F223D 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41006 1 0000000000000000 100 0 0 10 0
   7: 0100007F:223D 00000000:0000 0A 00000000:00000000 00:00000000 00000000  bob        0 41007 1 0000000000000000 100 0 0 10 0
   8: 0100007F:223D 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 notanum 1 0000000000000000 100 0 0 10 0
`

// tcp6Table is /proc/net/tcp6 text: a listener on [::1]:8765, one on
// [::]:22 and a TIME_WAIT entry on 8765.
const tcp6Table = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000001000000:223D 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 52001 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 52002 1 0000000000000000 100 0 0 10 0
   2: 00000000000000000000000001000000:223D 00000000000000000000000001000000:A1B2 06 00000000:00000000 03:00000F9A 00000000     0        0 0 3 0000000000000000
`

func TestParseListeners(t *testing.T) {
	tests := []struct {
		name  string
		table string
		port  int
		want  []socket
	}{
		{"ipv4", tcp4Table, 8765, []socket{{41001, 1000}, {41004, 193}}},
		{"ipv4 other port", tcp4Table, 22, []socket{{41002, 0}}},
		{"ipv6", tcp6Table, 8765, []socket{{52001, 1000}}},
		{"ipv6 other port", tcp6Table, 22, []socket{{52002, 0}}},
		{"no match", tcp4Table, 9999, nil},
		{"empty", "", 8765, nil},
		{"header only", strings.SplitAfter(tcp4Table, "\n")[0], 8765, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseListeners(strings.NewReader(tt.table), tt.port)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestParseListenersReadError(t *testing.T) {
	if _, err := parseListeners(errReader{}, 80); err == nil {
		t.Fatal("want read error")
	}
}

func TestIsAnki(t *testing.T) {
	tests := []struct {
		name string
		o    Owner
		want bool
	}{
		{"launcher", Owner{Name: "anki", Cmdline: "/usr/bin/python3 /usr/bin/anki"}, true},
		{"capitalised", Owner{Name: "python3", Cmdline: "/Applications/Anki.app/Contents/MacOS/Anki"}, true},
		{"aqt module", Owner{Name: "python3", Cmdline: "python3 -m aqt"}, true},
		{"flatpak", Owner{Name: "bwrap", Cmdline: "bwrap --args 42 net.ankiweb.Anki"}, true},
		{"ankitool itself", Owner{Name: "ankitool", Cmdline: "/home/u/go/bin/ankitool port"}, false},
		{"ankitool tests", Owner{Name: "ankitool.test", Cmdline: "/tmp/go-build1/b001/ankitool.test -test.v"}, false},
		{"ankitool next to anki", Owner{Name: "ankitool", Cmdline: "ankitool --profile anki"}, true},
		{"other program", Owner{Name: "python3", Cmdline: "python3 -m http.server 8765"}, false},
		{"empty", Owner{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsAnki(tt.o); got != tt.want {
				t.Errorf("IsAnki(%+v) = %v, want %v", tt.o, got, tt.want)
			}
		})
	}
}

func TestHiddenError(t *testing.T) {
	var err error = &HiddenError{Port: 8765, UIDs: []int{0, 193}}
	if !errors.Is(err, ErrHidden) {
		t.Fatal("HiddenError does not match ErrHidden")
	}
	if msg := err.Error(); !strings.Contains(msg, "8765") || !strings.Contains(msg, "0, 193") {
		t.Errorf("message %q lacks port or uids", msg)
	}
}

func TestInvalidPort(t *testing.T) {
	for _, port := range []int{-1, 0, 65536} {
		if _, err := Find(port); err == nil || errors.Is(err, ErrUnsupported) {
			t.Errorf("Find(%d) = %v; want an invalid port error", port, err)
		}
		if err := Stop(t.Context(), 12345, port, StopOptions{}); err == nil || errors.Is(err, ErrUnsupported) {
			t.Errorf("Stop(port %d) = %v; want an invalid port error", port, err)
		}
	}
}
