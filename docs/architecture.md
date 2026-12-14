# Architecture

ankitool is a single Go binary that sits next to Anki. Anki stays in charge of
cards, scheduling and review history; ankitool adds written exams, exam
analysis and an MCP server for AI agents.

```
  Phone (AnkiDroid / AnkiMobile)        Other computers
              \                          /
               └── Sync (AnkiWeb or self-hosted) ──┘
                              │
              Anki desktop: cards, scheduling, review history
                └─ AnkiConnect add-on  ── 127.0.0.1:8765 (HTTP JSON)
                              │
              ankitool (this repository)
                ├─ decks, setup, sync      thin commands over AnkiConnect
                ├─ exam                    terminal exam (Bubble Tea)
                ├─ report                  analysis of past exams
                ├─ port                    who holds AnkiConnect's port
                └─ mcp                     MCP over stdio ◄── AI agent
                              │
              exams.db (SQLite): exam sessions and typed answers
```

## Who owns what

| Data | Owner | Who may change it |
|---|---|---|
| Cards, notes, decks | Anki | You in Anki; the agent may add one note per call |
| Scheduling and review history | Anki | Only Anki's reviewer. ankitool never changes it |
| Exam sessions, typed answers, results | ankitool (`exams.db`) | Only ankitool |

ankitool makes exactly three kinds of change in Anki:

1. adds a note (`add_card` MCP tool), one per call, tagged `agent-added`;
2. adds the tag `exam-weak` to notes you got wrong in an exam, if you ask;
3. creates or updates the `Basic (long answer)` note type (`ankitool setup`;
   the MCP server only creates it when missing, never overwrites it).

It never deletes, never edits existing notes, and never answers or
reschedules cards (AnkiConnect's `answerCards` is deliberately unused).

## Packages

```
cmd/ankitool              CLI entry point: one file per subcommand
internal/config           settings from environment variables
internal/ankiconnect      typed AnkiConnect client and error model
  └─ ankiconnecttest      in-memory fake AnkiConnect for tests
internal/cardtext         card HTML → terminal text; card classification; shortening
internal/notetype         embedded "Basic (long answer)" note type
internal/store            exam database (SQLite, pure Go)
internal/exam             card selection and exam session logic
  └─ tui                  Bubble Tea interface for taking an exam
internal/report           analysis of stored exams
internal/mcpserver        MCP tools over stdio
internal/portinfo         which process holds a TCP port (Linux)
```

Dependency rules:

- `internal/*` packages never import `cmd/`.
- Lower layers (`ankiconnect`, `cardtext`, `store`, `config`, `portinfo`)
  import nothing but `ankiconnect`'s types: `cardtext` reads
  `ankiconnect.CardInfo`, and `config` uses `ankiconnect.DefaultURL`.
- `mcpserver` imports `config` only for the names of environment variables,
  so its error hints never drift from what ankitool reads.
- Feature packages (`exam`, `report`, `mcpserver`, `notetype`) declare small
  interfaces for what they need from Anki or the store ("accept interfaces,
  return structs"), so they can be tested with fakes.
- Only `cmd/ankitool` wires concrete types together.

Imports, lower layers at the bottom (no cycles; Go would reject them):

```
cmd/ankitool ─► exam/tui ─► exam ─┐
     │                            ├─► cardtext ─┐
     ├────────► mcpserver ────────┤             ├─► ankiconnect
     │                 └─► notetype ────────────┘
     ├────────► report ───────────┤
     │                            └─► store
     └────────► config, portinfo
```

### One rule, one place

Rules that more than one feature depends on live in a single lower-layer
function, so the exam screen, `ankitool report` and the MCP server can never
disagree:

| Rule | Defined in | Used by |
|---|---|---|
| Score = (correct + ½ partial) / graded, from 0 to 1 | `store.Tally` | exam, report, mcpserver |
| A card's question, answer and kind | `cardtext.FromCard` | exam, mcpserver |
| A deck name as a literal Anki search | `ankiconnect.DeckSearch` | exam, mcpserver |
| Whether `ANKICONNECT_URL` is on this machine | `config.IsLocal` | `ankitool port` |
| A missing exam database reads as empty and is not created | `store.Reader` | `ankitool report`, `ankitool mcp` |
| Text shortened to one line for display, ending in "…" | `cardtext.Shorten` | report, mcpserver |

When a second package needs one of these, it calls the function instead of
copying it.

## Error model

`ankiconnect` classifies every failure so callers can give useful advice:

| Error | Meaning | CLI exit code |
|---|---|---|
| `ErrUnreachable` | nothing listens on the URL: Anki closed, or AnkiConnect lost its port | 3 |
| `ErrTimeout` | Anki accepted but did not answer: usually a modal dialog | 3 |
| `*NotAnkiConnectError` | another program answered on the port | 3 |
| `*APIError` | AnkiConnect refused: wrong key, duplicate, unknown deck… | 1 |
| usage errors | bad flags or arguments | 2 |

Every request has a deadline (10 s, 2 min for sync). The client never scans
ports or retries on other URLs, so the API key is only ever sent to the
configured endpoint.

## Data flow of an exam

1. `exam` runs an Anki search (`findCards`), shuffles the IDs, and fetches
   cards (`cardsInfo`, `notesInfo`) in batches of 50 until it has enough
   usable questions.
2. Cards a terminal cannot show (cloze, image occlusion, image-only) are
   skipped and counted.
3. Each answer is written to `exams.db` as soon as it is graded, with a copy
   of the question and answer text, so a crash loses at most one question and
   old exams stay readable after cards change.
4. `report` and the `exam_results` MCP tool read only `exams.db`.

## Why these dependencies

| Dependency | Why |
|---|---|
| `golang.org/x/net/html` | HTML parsing maintained by the Go team |
| `modernc.org/sqlite` | SQLite without cgo: plain `go build` everywhere |
| `charm.land/bubbletea/v2`, `bubbles/v2`, `lipgloss/v2` | mature terminal UI with a multi-line textarea (v1 is deprecated upstream) |
| `modelcontextprotocol/go-sdk` | the official MCP SDK for Go |

Everything else is the standard library.
