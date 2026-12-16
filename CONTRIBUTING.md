# Contributing

Thanks for helping. ankitool is small on purpose; please keep it that way.

## Ground rules

- **Never change Anki scheduling.** No `answerCards`, no rescheduling, no
  deleting. See the ownership table in [docs/architecture.md](docs/architecture.md).
- **Few dependencies.** Prefer the standard library. A new dependency needs a
  reason in the pull request.
- **No network calls except AnkiConnect**, and only to the configured URL.
- **In `mcp` mode, stdout carries the protocol.** Log to stderr only.

## Development

You need Go 1.27.5 or newer. Once per machine, install the linter CI uses:

```sh
make tools    # installs golangci-lint into $(go env GOPATH)/bin; put that on your PATH
```

Then:

```sh
make test     # unit tests
make race     # tests with the race detector
make lint     # go vet, gofmt, golangci-lint
make build    # bin/ankitool
```

Tests never need a real Anki: use `internal/ankiconnect/ankiconnecttest`, an
in-memory fake AnkiConnect. Before a release, also try the change by hand
against a test profile in Anki.

Some `internal/report` tests compare output with golden files in
`internal/report/testdata/`. If you change report output on purpose,
rewrite them and review the diff before committing:

```sh
go test ./internal/report -update
git diff internal/report/testdata
```

## Code style

- Standard Go style: `gofmt`, [Effective Go](https://go.dev/doc/effective_go),
  [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments).
- Every package has a package comment; every exported name has a doc comment.
- Packages declare the small interfaces they need ("accept interfaces, return
  structs"); only `cmd/ankitool` wires concrete types.
- Errors are wrapped with context (`fmt.Errorf("...: %w", err)`) and checked
  with `errors.Is`/`errors.As`, never by string matching outside
  `internal/ankiconnect`.
- Table-driven tests; no sleeps where a channel or fake clock works.

## Commits and pull requests

- Small, focused commits with [Conventional Commit](https://www.conventionalcommits.org/)
  subjects: `feat(exam): ...`, `fix(store): ...`, `docs: ...`, `test: ...`.
- One feature per pull request, with tests and docs updated together.
- Add a line to `CHANGELOG.md` under "Unreleased".

## Releases

Versions follow [Semantic Versioning](https://semver.org/) and come from git
tags: `make build` and `go install …@vX.Y.Z` both report the tag through
`ankitool version`.

1. In `CHANGELOG.md`, rename "Unreleased" to `## [X.Y.Z] - YYYY-MM-DD` and
   start a new empty "Unreleased" section above it.
2. Commit that as `chore: release vX.Y.Z`.
3. Tag and push: `git tag -a vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z`.
