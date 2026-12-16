# Setup

A one-time setup. Do steps 1–4 on a **test profile** first
(Anki → File → Switch Profile → Add), then repeat them on your real profile.

## 1. Anki and AnkiConnect

1. Install Anki desktop (2.1.50 or newer).
2. Tools → Add-ons → Get Add-ons → code `2055492159` (AnkiConnect). Restart Anki.
3. Check: `ankitool decks` should list your decks.

AnkiConnect only works while Anki desktop is open.

## 2. Set an API key (recommended)

Without a key, any program or web page on your computer that can reach
`127.0.0.1:8765` can use AnkiConnect.

1. Tools → Add-ons → AnkiConnect → Config. Set a random value:

   ```json
   "apiKey": "paste-a-long-random-string-here",
   "webBindAddress": "127.0.0.1"
   ```

   Keep `webBindAddress` as `127.0.0.1`; never use `0.0.0.0`.
2. Restart Anki.
3. In your shell profile: `export ANKICONNECT_KEY=paste-a-long-random-string-here`

## 3. Create the long-answer note type

```sh
ankitool setup
```

This creates `Basic (long answer)` with fields `Front` and `Back`. Open a card
of that type in Anki and check that Enter adds a new line in the answer box
and that your text appears next to the correct answer after flipping.

Running `setup` again restores ankitool's version of the templates if you
changed them. It never changes the fields.

## 4. If port 8765 is taken

```sh
ankitool port            # which program holds the port
ankitool port --kill     # stop it (asks first; CLI only)
```

To move AnkiConnect instead, set `"webBindPort": 8766` in its config, restart
Anki, and `export ANKICONNECT_URL=http://127.0.0.1:8766`.

## 5. Sync

Pick one:

- **AnkiWeb** (simplest): log in from Anki → Sync.
- **Self-hosted**: `SYNC_USER1=user:pass anki --syncserver`, then set the
  server URL in Anki → Preferences → Syncing on every device. Keep it on your
  LAN or VPN, or put it behind HTTPS.

Also enable Preferences → Syncing → "Automatically sync on profile open/close".

Sync is not a backup, and never put Anki's data folder in Dropbox, Syncthing
or git.

## 6. Connect an AI agent

```sh
claude mcp add anki -e ANKICONNECT_KEY="$ANKICONNECT_KEY" -- "$(command -v ankitool)" mcp
```

If you moved the port, add `-e ANKICONNECT_URL=http://127.0.0.1:8766`.
Keep tool approval on for `add_card` and `sync`. See [mcp.md](mcp.md).

## 7. Weak-card study deck

After an exam, ankitool can tag the notes you got wrong with `exam-weak`.
Create a filtered deck (Tools → Create Filtered Deck) with search
`tag:exam-weak` and rebuild it whenever you want to study those cards.

## 8. Backups

- Anki keeps automatic backups; also export a `.colpkg` monthly
  (File → Export → "Anki Collection Package").
- Copy the exam database somewhere safe (on Linux,
  `~/.local/share/ankitool/exams.db`; other platforms are listed under
  [Configuration](../README.md#configuration)). It is only written by ankitool.
