# Port tool

AnkiConnect listens on `127.0.0.1:8765`. If another program got there
first, AnkiConnect cannot start its server and every ankitool command fails
with "not reachable" or "not AnkiConnect". `ankitool port` tells you who
holds the port and can stop that program for you.

```sh
ankitool port                  # show what listens on AnkiConnect's port
ankitool port --kill           # stop it, after asking
ankitool port --kill --force   # ... and use SIGKILL if it ignores SIGTERM
```

The port and host come from `ANKICONNECT_URL` (default
`http://127.0.0.1:8765`).

## What it shows

Nothing on the port:

```
$ ankitool port
Nothing listens on port 8765. Start Anki (with AnkiConnect).
```

Anki holds it. ankitool also asks AnkiConnect for its version, so you know
whether the add-on is actually answering:

```
$ ankitool port
Port 8765 is held by:
  anki (pid 41210, user alice)
    /usr/bin/python3 /usr/bin/anki

AnkiConnect is answering on port 8765.
```

Another of your programs holds it:

```
$ ankitool port
Port 8765 is held by:
  python3 (pid 52817, user alice)
    python3 -m http.server 8765

This is not Anki, so AnkiConnect cannot use port 8765.
Stop it with `ankitool port --kill`, or move AnkiConnect to another port (see docs/port.md).

$ ankitool port --kill
Port 8765 is held by:
  python3 (pid 52817, user alice)
    python3 -m http.server 8765

This will send SIGTERM to python3 (pid 52817).
Stop python3 (pid 52817)? [y/N] y
Port 8765 is free. Restart Anki so AnkiConnect can use it.
```

Another user or root holds it. Their processes are not visible to you, so
ankitool says so and shows the command that would tell you more:

```
$ ankitool port
Something listens on port 8765, but it belongs to another user (root), so ankitool cannot see which program it is.
To see it: sudo ss -ltnp 'sport = :8765'
```

A program is recognised as Anki when its name or command line contains
`anki` or `aqt` (Anki's Python package), ignoring case; `ankitool` itself
does not count.

## Safety rules

`--kill` is meant for the common accident of a forgotten dev server on
8765, nothing more:

- It **asks first**. Only `y` or `yes` stops the program; anything else,
  including an empty line or closed input, aborts.
- It **never stops Anki.** Close Anki from its own window.
- It **only stops your own programs.** Programs of other users or root are
  never signalled, and ankitool never runs `sudo` or asks for more
  privileges.
- It refuses PID 1 and below and ankitool's own process, and stops nothing
  when several processes share the port.
- Just before signalling it checks again that the process still holds the
  port, and it signals through a process handle (a pidfd on Linux 5.3+), so
  a PID reused by another program in the meantime is never hit.
- It sends SIGTERM and waits up to 5 seconds. SIGKILL is only sent with
  `--force`; without it ankitool tells you to rerun with `--force`.
- `--force` without `--kill` is a usage error (exit code 2).
- It only works when `ANKICONNECT_URL` points to this machine
  (`localhost`, `127.0.0.0/8` or `::1`). For any other host it says so and
  does nothing.
- **CLI only.** The port tool is not, and must never be, exposed through
  the MCP server: an AI agent cannot look up or stop processes.

## The alternative: move AnkiConnect

If the other program has a good reason to use 8765, leave it alone and move
AnkiConnect instead:

1. In Anki: Tools → Add-ons → AnkiConnect → Config, set
   `"webBindPort": 8766`.
2. Restart Anki.
3. Point ankitool at the new port:

   ```sh
   export ANKICONNECT_URL=http://127.0.0.1:8766
   ```

`ankitool port` then checks 8766.

## Platform support

Finding the program uses `/proc` and works on **Linux** only. On other
systems `ankitool port` prints a command to run instead:

| System | Command |
|---|---|
| macOS, BSD | `lsof -nP -iTCP:8765 -sTCP:LISTEN` |
| Windows | `netstat -ano \| findstr :8765` |

Inside containers or sandboxes with their own PID namespace, a listening
socket may be visible while its process is not; ankitool then reports that
it cannot see the program.
