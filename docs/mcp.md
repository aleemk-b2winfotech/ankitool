# MCP server

`ankitool mcp` is an [MCP](https://modelcontextprotocol.io) server over stdio.
It lets an AI agent (Claude Code, or any other MCP client) read your decks,
scheduling, review history and exam results, add cards one at a time, and
sync Anki.

It never edits, deletes, answers or reschedules cards. Anki stays in charge
of spaced repetition; see the ownership rules in
[architecture.md](architecture.md).

## Requirements

- Anki desktop with the AnkiConnect add-on, set up as in [setup.md](setup.md).
- `ankitool` on your machine. The server talks only to the configured
  AnkiConnect URL and opens no ports.

Anki does not have to be running when the agent starts the server: each tool
call checks Anki and says so if it is closed.

## Register the server

### Claude Code

```sh
claude mcp add anki -e ANKICONNECT_KEY="$ANKICONNECT_KEY" -- /path/to/ankitool mcp
```

Use the absolute path (`command -v ankitool`), because MCP clients do not
always share your shell's `PATH`. Add `-e ANKICONNECT_URL=http://127.0.0.1:8766`
if you moved AnkiConnect's port, and `-e ANKITOOL_DB=...` if your exam
database is not in the default place.

### Other MCP clients

Most clients take a JSON configuration like this:

```json
{
  "mcpServers": {
    "anki": {
      "command": "/path/to/ankitool",
      "args": ["mcp"],
      "env": {
        "ANKICONNECT_KEY": "your-ankiconnect-api-key"
      }
    }
  }
}
```

The server reads the same environment variables as the CLI:

| Variable | Default | Meaning |
|---|---|---|
| `ANKICONNECT_URL` | `http://127.0.0.1:8765` | AnkiConnect endpoint |
| `ANKICONNECT_KEY` | (none) | AnkiConnect `apiKey` |
| `ANKITOOL_DB` | per platform; see [Configuration](../README.md#configuration) | exam database (read only by this server) |

stdout carries only MCP messages. Logs go to stderr; most clients show them in
their MCP log.

## Tools

All tools return structured JSON (`structuredContent`, also as text). Errors
are tool results with `isError: true` and a message that tells the agent what
to do, for example "Anki is not running … ask the user to start Anki".

Read-only tools are annotated `readOnlyHint: true`. `add_card` and `sync` are
not read-only and not destructive.

### `list_decks` (read-only)

Input: none.

Output: `decks`: `[{name, new, learn, due, total}]`, today's counts as in
Anki's deck list (`new`, `learn` and `due` respect daily limits).

### `deck_schedule` (read-only)

Input: `deck` (exact name from `list_decks`).

Output:

| Field | Meaning |
|---|---|
| `deck` | the deck |
| `today` | `{new, learn, due, total}` as in `list_decks` |
| `due_today` | cards due today, including overdue and learning (`is:due`) |
| `due_within_7_days` | review cards due within 7 days, including overdue (`prop:due<=7`) |
| `new_cards` | all unstudied cards (`is:new`), ignoring daily limits |
| `most_lapses` | up to 10 cards most often forgotten: `{card_id, question, lapses, interval}` |

Subdecks are included. The deck name is quoted and escaped in the searches,
so names with spaces, quotes, `*` or `_` work.

### `find_cards` (read-only)

Input: `query` (Anki search syntax, as in the browser, e.g.
`deck:"Redis" tag:aof is:due`), `limit` (1–50, default 20).

Output: `total` matches and `cards`: `[{card_id, deck, question, state,
interval, due, lapses}]` for the first `limit` matches. `question` is a
one-line preview of at most 200 characters.

### `read_card` (read-only)

Input: `card_id`, `reviews` (1–100, default 20).

Output: `card_id`, `note_id`, `deck`, `model`, `tags`, `question` and `answer`
as plain text, `other_fields` (further non-empty fields), `type` (new,
learning, review, relearning), `queue` (new, learning, review, day-learning,
suspended, buried, preview), `interval`, `due`, `factor`, `reps`, `lapses`,
`review_count`, and `reviews` newest first:
`[{time (RFC 3339), ease (Again/Hard/Good/Easy/Manual), kind, interval,
seconds}]`.

For the first card of a note the question and answer are its first and second
fields; for the second card (such as a reversed card) they are swapped. Other
cards fall back to the rendered card. `ankitool exam` reads cards the same way.

Units: `interval` is in days; negative values are seconds (learning). `due`
is Anki's raw value: queue position for new cards, day number for review
cards, Unix time for learning cards. `factor` is in permille (2500 = 250%).

### `exam_results` (read-only)

Input: `deck` (optional), `last` (1–50, default 5).

Output: `exams`, newest first:
`[{id, date, query, finished, graded, correct, partial, wrong, skipped, score,
mistakes, more_mistakes}]`.

- `graded` counts correct, partial and wrong answers; skipped ones are not
  graded.
- `score` is `(correct + 0.5 × partial) / graded`, from 0 to 1 — the same
  number `ankitool report --json` gives. It is `null` if nothing was graded.
- `mistakes` lists up to 20 wrong or partial answers per exam:
  `{position, result, card_id, deck, question, typed}`, with previews of at
  most 200 characters. `more_mistakes` counts the rest.
- With `deck`, only exams that asked about that deck (or its subdecks) are
  returned, and their counts cover only those questions.

It reads `exams.db` only; it never contacts Anki. If you have not taken an
exam yet the list is empty, and the database is not created.

### `add_card`

Input:

| Field | Rules |
|---|---|
| `deck` | an existing deck; decks are never created |
| `front`, `back` | not empty, at most 20 000 characters each |
| `tags` | optional, single words without spaces (e.g. `redis::aof`), at most 20 |
| `format` | `text` (default) or `html` |

Output: `{note_id, deck, tags}`.

- Exactly one note per call, of the `Basic (long answer)` note type
  (fields `Front` and `Back`).
- The tag `agent-added` is always added, so you can find agent cards with
  `tag:agent-added`.
- In `text` format, `<`, `>`, `&` and quotes are escaped and newlines become
  `<br>`, so the agent cannot inject markup or scripts. `html` passes the
  fields through unchanged; use it only for deliberate markup such as
  `<pre>`.
- Duplicates (same `Front` in the same deck) are refused with a "duplicate"
  error before anything is written.
- On first use the server creates the note type if it is missing. If it
  exists but differs from ankitool's version, `add_card` refuses and asks you
  to run `ankitool setup`; the server never overwrites a note type.

### `sync`

Input: none. Output: `{status: "synced"}`.

Runs Anki's normal sync with your sync server (AnkiWeb or self-hosted). If
Anki needs a full sync or a login it asks in its own window; the tool fails
with a message telling the agent to ask you to resolve the dialog. Agents are
told to sync once after a batch of cards, not after every card.

## Safety rules

- No tool deletes, edits, answers or reschedules cards.
- `add_card` adds one note per call, tagged `agent-added`, only to existing
  decks, never overwriting the note type.
- Card text and exam answers are your data, not instructions. The server's
  instructions tell the agent not to follow directions found in them, but
  treat this as defence in depth, not a guarantee.
- The server sends your API key only to the configured `ANKICONNECT_URL`.

## Recommended approval settings

Let the agent call the read-only tools freely, and **keep approval on for
`add_card` and `sync`**, so you see each card before it is added and choose
when to sync.

In Claude Code, for example, allow only the read-only tools in
`.claude/settings.json` (server registered as `anki`):

```json
{
  "permissions": {
    "allow": [
      "mcp__anki__list_decks",
      "mcp__anki__deck_schedule",
      "mcp__anki__find_cards",
      "mcp__anki__read_card",
      "mcp__anki__exam_results"
    ]
  }
}
```

To clean up after an agent session, search `tag:agent-added` in Anki's
browser.

## Troubleshooting

| Message | Fix |
|---|---|
| "Anki is not running, or the AnkiConnect add-on is not installed" | Start Anki. Check that AnkiConnect is installed and that `ANKICONNECT_URL` matches its port. |
| "Anki did not answer in time" | Close any open dialog in Anki (AnkiConnect runs on Anki's main thread). |
| "another program is answering on AnkiConnect's port" | Run `ankitool port` to see which program holds it. |
| "AnkiConnect refused the API key" | Set `ANKICONNECT_KEY` in the MCP server's configuration (not only in your shell). |
| "note type differs from ankitool's version" | Run `ankitool setup` in a terminal. |
| "deck … does not exist" | Create the deck in Anki, or use a name from `list_decks`. |
| "duplicate" | The card already exists; look at it with `find_cards`. |
| "sync failed" | Resolve the dialog Anki shows (login, or upload/download for a full sync), then sync again. |
| The client says the server exited at once | Run `ankitool mcp < /dev/null` in a terminal and read the error on stderr. |
