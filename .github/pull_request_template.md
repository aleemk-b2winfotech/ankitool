## What and why

<!-- One feature or fix per pull request. Link the issue if there is one. -->

## Checklist

- [ ] Does not change Anki scheduling: no `answerCards`, rescheduling, deleting or editing existing notes
- [ ] No new dependency, or the reason is given above
- [ ] No network calls except to the configured AnkiConnect URL
- [ ] Tests added or updated (they use `ankiconnecttest`, not a real Anki)
- [ ] Docs updated (`README.md`, `docs/`) if behaviour or flags changed
- [ ] A line added to `CHANGELOG.md` under "Unreleased"
- [ ] `make test lint` passes
