package config

import (
	"runtime"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("default paths are platform specific")
	}
	c, err := FromEnv(env(map[string]string{"HOME": "/home/u"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.AnkiURL != "http://127.0.0.1:8765" || c.DBPath != "/home/u/.local/share/ankitool/exams.db" {
		t.Fatalf("defaults = %+v", c)
	}
	c, _ = FromEnv(env(map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "/data"}))
	if c.DBPath != "/data/ankitool/exams.db" {
		t.Fatalf("XDG_DATA_HOME ignored: %s", c.DBPath)
	}
}

func TestOverrides(t *testing.T) {
	c, err := FromEnv(env(map[string]string{EnvURL: "http://127.0.0.1:8766", EnvKey: "k", EnvDB: "/tmp/x.db"}))
	if err != nil || c.AnkiURL != "http://127.0.0.1:8766" || c.AnkiKey != "k" || c.DBPath != "/tmp/x.db" {
		t.Fatalf("FromEnv = %+v, %v", c, err)
	}
}

func TestPort(t *testing.T) {
	cases := map[string]int{
		"http://127.0.0.1:8765": 8765,
		"http://localhost":      80,
		"https://anki.lan":      443,
	}
	for in, want := range cases {
		if got, err := Port(in); err != nil || got != want {
			t.Errorf("Port(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"127.0.0.1:8765", "ftp://x", "http://:99", "http://x:99999"} {
		if _, err := Port(bad); err == nil {
			t.Errorf("Port(%q) accepted a bad URL", bad)
		}
	}
}

func TestIsLocal(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost:8765": true, "http://LOCALHOST:8765": true, "http://localhost.:8765": true,
		"http://127.0.0.1:8765": true, "http://127.1.2.3": true, "http://[::1]:8765": true,
		"http://192.0.2.10:9999": false, "http://0.0.0.0:8765": false, "https://anki.example.com": false,
		"://bad": false,
	} {
		if _, got := IsLocal(raw); got != want {
			t.Errorf("IsLocal(%q) = %v, want %v", raw, got, want)
		}
	}
}
