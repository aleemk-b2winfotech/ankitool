# ankitool

Written exams and an AI-agent bridge for your [Anki](https://apps.ankiweb.net/) decks, in one Go binary.

Anki is excellent at spaced repetition. ankitool adds what it does not do:

- **Exams in the terminal.** Draw questions from any Anki search, type long answers, compare them with the
  correct answer, and grade yourself. Results are saved for later analysis.
- **Analysis.** Scores over time, weak decks and tags, slow questions, and the cards Anki thinks you know
  but you still get wrong.
- **An MCP server.** Lets an AI agent (Claude Code, or any MCP client) read your decks, scheduling and
  review history, add cards one at a time, and trigger a sync.
- **A long-answer note type.** `Basic (long answer)` shows a multi-line answer box on the front and your
  answer next to the correct one on the back, on desktop and mobile.

ankitool never changes your scheduling. Anki stays in charge; see [docs/architecture.md](docs/architecture.md).

> **Status:** early development. Try it on a test profile in Anki before using it on your real collection.

## Requirements

- Anki desktop 2.1.50 or newer, running, with the [AnkiConnect](https://ankiweb.net/shared/info/2055492159)
  add-on (code `2055492159`).
- Go 1.27.5 or newer to build from source.

## Install

```sh
go install github.com/aleemkin/ankitool/cmd/ankitool@latest
```

Or from a clone:

```sh
make build        # writes bin/ankitool
```

## Quick start

```sh
ankitool decks                                    # check the connection; list decks
ankitool setup                                    # create the "Basic (long answer)" note type
ankitool exam --deck Redis --count 20             # 20 random cards from a deck
ankitool exam --query "deck:Redis prop:ivl>=21"   # any Anki search: here, mature cards only
ankitool report                                   # analyse your exams
```

Full setup, including the API key, sync and the agent: [docs/setup.md](docs/setup.md).

## Commands

| Command | What it does |
|---|---|
| `decks` | List decks with today's new, learning and due counts |
| `exam` | Take a written exam drawn from your cards ([docs/exam.md](docs/exam.md)) |
| `report` | Analyse past exams ([docs/report.md](docs/report.md)) |
| `setup` | Create or update the `Basic (long answer)` note type |
| `sync` | Sync Anki with AnkiWeb or your own sync server |
| `port` | Show, and optionally stop, the program holding AnkiConnect's port; Linux only ([docs/port.md](docs/port.md)) |
| `mcp` | Serve MCP over stdio for AI agents ([docs/mcp.md](docs/mcp.md)) |
| `version` | Print the version |

Exit codes: `0` success, `1` error, `2` bad usage, `3` AnkiConnect not reachable.

## Configuration

Environment variables only; there is no config file.

| Variable | Default | Meaning |
|---|---|---|
| `ANKICONNECT_URL` | `http://127.0.0.1:8765` | AnkiConnect endpoint |
| `ANKICONNECT_KEY` | (none) | AnkiConnect `apiKey`, if you set one (recommended) |
| `ANKITOOL_DB` | see below | Exam database |

The exam database defaults to your platform's application-data folder:

| Platform | Default `ANKITOOL_DB` |
|---|---|
| Linux | `$XDG_DATA_HOME/ankitool/exams.db`, or `~/.local/share/ankitool/exams.db` if `XDG_DATA_HOME` is unset |
| macOS | `~/Library/Application Support/ankitool/exams.db` |
| Windows | `%LOCALAPPDATA%\ankitool\exams.db` |

## Use with an AI agent

```sh
claude mcp add anki -e ANKICONNECT_KEY="$ANKICONNECT_KEY" -- ankitool mcp
```

See [docs/mcp.md](docs/mcp.md) for the tools and their safety rules.

## Documentation

- [Setup](docs/setup.md)
- [Architecture](docs/architecture.md)
- [Exams](docs/exam.md) · [Reports](docs/report.md) · [MCP server](docs/mcp.md) · [Port tool](docs/port.md)
- [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Changelog](CHANGELOG.md)

## License

[MIT](LICENSE). ankitool is not affiliated with Anki or AnkiConnect.
