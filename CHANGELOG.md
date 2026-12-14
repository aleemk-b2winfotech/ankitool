# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## Unreleased

### Added

- AnkiConnect client with typed actions, deadlines and classified errors.
- In-memory fake AnkiConnect for tests.
- Card HTML to text conversion and card classification.
- Embedded `Basic (long answer)` note type; `ankitool setup`.
- Exam database (SQLite, pure Go) with schema migrations.
- `ankitool decks`, `ankitool sync`, `ankitool version`.
- `ankitool exam`: written exams from any Anki search in a terminal UI, saved
  answer by answer, with an optional time limit and `exam-weak` tagging.
- `ankitool report`: scores, trend, weakest decks and tags, time per question,
  known-but-missed and repeat-miss analysis of past exams, with `--json`.
- `ankitool mcp`: MCP server over stdio with `list_decks`, `deck_schedule`,
  `find_cards`, `read_card`, `exam_results`, `add_card` and `sync`.
- `ankitool port`: show, and optionally stop, the program holding
  AnkiConnect's port (Linux).
