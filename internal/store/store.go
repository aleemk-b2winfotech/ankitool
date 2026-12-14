// Package store keeps ankitool's own data: exam sessions and the answers
// typed in them. It lives in a SQLite file separate from Anki's collection;
// ankitool never writes to Anki's database.
//
// Answers copy the question and correct answer text at exam time, so old
// exams stay readable after cards are edited or deleted in Anki.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, registered as "sqlite"
)

// Result is how an answer was graded.
type Result string

const (
	// Correct means the answer was right.
	Correct Result = "correct"
	// Partial means the answer was partly right; it counts half.
	Partial Result = "partial"
	// Wrong means the answer was wrong.
	Wrong Result = "wrong"
	// Skipped means the question was shown but not answered.
	Skipped Result = "skipped"
)

// Valid reports whether r is one of the known results.
func (r Result) Valid() bool {
	switch r {
	case Correct, Partial, Wrong, Skipped:
		return true
	}
	return false
}

// Exam is one exam session.
type Exam struct {
	ID        int64
	StartedAt time.Time
	// FinishedAt is zero while the exam is running or if it was interrupted.
	FinishedAt time.Time
	// Query is the Anki search query the cards were drawn from.
	Query string
	// Requested is how many questions were asked for.
	Requested int
}

// Finished reports whether the exam ran to the end.
func (e Exam) Finished() bool { return !e.FinishedAt.IsZero() }

// Answer is one answered (or skipped) question.
type Answer struct {
	ExamID int64
	// Position is the question's 1-based position in the exam.
	Position int
	CardID   int64
	NoteID   int64
	Deck     string
	Tags     []string
	// Question and CorrectAnswer are plain-text copies taken at exam time.
	Question      string
	CorrectAnswer string
	Typed         string
	Result        Result
	// Duration is the time from showing the question to grading it.
	Duration   time.Duration
	AnsweredAt time.Time
	// Card scheduling state at exam time, copied from Anki.
	CardInterval int
	CardReps     int
	CardLapses   int
}

// Store is an open exam database. It is safe for concurrent use.
type Store struct{ db *sql.DB }

// Open opens (creating if needed) the database at path and migrates it to
// the current schema. Parent directories are created with mode 0700.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
	}
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	if path == ":memory:" {
		// Every new connection to :memory: is a new, empty database.
		db.SetMaxOpenConns(1)
	}
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// migrations[i] moves the schema from version i to i+1. Append only; never
// edit a migration that has been released.
var migrations = []string{
	`CREATE TABLE exams (
		id          INTEGER PRIMARY KEY,
		started_at  INTEGER NOT NULL, -- unix milliseconds
		finished_at INTEGER,          -- NULL while running or if interrupted
		query       TEXT    NOT NULL,
		requested   INTEGER NOT NULL
	);
	CREATE TABLE answers (
		exam_id        INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
		position       INTEGER NOT NULL,
		card_id        INTEGER NOT NULL,
		note_id        INTEGER NOT NULL,
		deck           TEXT    NOT NULL,
		tags           TEXT    NOT NULL, -- space-separated, like Anki
		question       TEXT    NOT NULL,
		correct_answer TEXT    NOT NULL,
		typed          TEXT    NOT NULL,
		result         TEXT    NOT NULL CHECK (result IN ('correct','partial','wrong','skipped')),
		duration_ms    INTEGER NOT NULL,
		answered_at    INTEGER NOT NULL, -- unix milliseconds
		card_interval  INTEGER NOT NULL,
		card_reps      INTEGER NOT NULL,
		card_lapses    INTEGER NOT NULL,
		PRIMARY KEY (exam_id, position)
	);
	CREATE INDEX answers_card ON answers(card_id);
	CREATE INDEX answers_deck ON answers(deck);`,
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("store: database schema v%d is newer than this ankitool (v%d); upgrade ankitool", version, len(migrations))
	}
	for v := version; v < len(migrations); v++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("store: migrate: %w", err)
		}
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migrate to v%d: %w", v+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migrate to v%d: %w", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: migrate to v%d: %w", v+1, err)
		}
	}
	return nil
}

// StartExam records a new exam and returns it with its ID.
func (s *Store) StartExam(ctx context.Context, query string, requested int, now time.Time) (Exam, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO exams (started_at, query, requested) VALUES (?, ?, ?)`,
		now.UnixMilli(), query, requested)
	if err != nil {
		return Exam{}, fmt.Errorf("store: start exam: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Exam{}, fmt.Errorf("store: start exam: %w", err)
	}
	return Exam{ID: id, StartedAt: fromMillis(now.UnixMilli()), Query: query, Requested: requested}, nil
}

// SaveAnswer records one answer. Saving the same position twice replaces it.
func (s *Store) SaveAnswer(ctx context.Context, a Answer) error {
	if !a.Result.Valid() {
		return fmt.Errorf("store: invalid result %q", a.Result)
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO answers
		(exam_id, position, card_id, note_id, deck, tags, question, correct_answer, typed,
		 result, duration_ms, answered_at, card_interval, card_reps, card_lapses)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ExamID, a.Position, a.CardID, a.NoteID, a.Deck, strings.Join(a.Tags, " "),
		a.Question, a.CorrectAnswer, a.Typed, string(a.Result), a.Duration.Milliseconds(),
		a.AnsweredAt.UnixMilli(), a.CardInterval, a.CardReps, a.CardLapses)
	if err != nil {
		return fmt.Errorf("store: save answer: %w", err)
	}
	return nil
}

// FinishExam marks an exam as completed.
func (s *Store) FinishExam(ctx context.Context, examID int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE exams SET finished_at = ? WHERE id = ?`, now.UnixMilli(), examID)
	if err != nil {
		return fmt.Errorf("store: finish exam: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: finish exam %d: %w", examID, ErrNotFound)
	}
	return nil
}

// ErrNotFound is returned when an exam does not exist.
var ErrNotFound = errors.New("not found")

// Exam returns one exam by ID.
func (s *Store) Exam(ctx context.Context, id int64) (Exam, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, started_at, finished_at, query, requested FROM exams WHERE id = ?`, id)
	e, err := scanExam(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Exam{}, fmt.Errorf("store: exam %d: %w", id, ErrNotFound)
	}
	return e, err
}

// RecentExams returns up to limit exams, newest first. limit <= 0 means all.
func (s *Store) RecentExams(ctx context.Context, limit int) ([]Exam, error) {
	if limit <= 0 {
		limit = -1 // SQLite: no limit
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, started_at, finished_at, query, requested FROM exams ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list exams: %w", err)
	}
	defer rows.Close()
	var out []Exam
	for rows.Next() {
		e, err := scanExam(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AnswerFilter selects answers. Empty fields match everything.
type AnswerFilter struct {
	ExamIDs []int64
	// Deck matches the deck and its subdecks ("Redis" matches "Redis::AOF").
	Deck   string
	CardID int64
}

// Answers returns matching answers ordered by exam, then position.
func (s *Store) Answers(ctx context.Context, f AnswerFilter) ([]Answer, error) {
	var (
		where []string
		args  []any
	)
	if len(f.ExamIDs) > 0 {
		where = append(where, "exam_id IN (?"+strings.Repeat(",?", len(f.ExamIDs)-1)+")")
		for _, id := range f.ExamIDs {
			args = append(args, id)
		}
	}
	if f.Deck != "" {
		where = append(where, "(deck = ? OR deck LIKE ? ESCAPE '\\')")
		args = append(args, f.Deck, escapeLike(f.Deck)+"::%")
	}
	if f.CardID != 0 {
		where = append(where, "card_id = ?")
		args = append(args, f.CardID)
	}
	q := `SELECT exam_id, position, card_id, note_id, deck, tags, question, correct_answer, typed,
		result, duration_ms, answered_at, card_interval, card_reps, card_lapses FROM answers`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY exam_id, position"

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list answers: %w", err)
	}
	defer rows.Close()
	var out []Answer
	for rows.Next() {
		var (
			a           Answer
			tags, res   string
			durMs, atMs int64
		)
		if err := rows.Scan(&a.ExamID, &a.Position, &a.CardID, &a.NoteID, &a.Deck, &tags,
			&a.Question, &a.CorrectAnswer, &a.Typed, &res, &durMs, &atMs,
			&a.CardInterval, &a.CardReps, &a.CardLapses); err != nil {
			return nil, fmt.Errorf("store: scan answer: %w", err)
		}
		a.Tags = strings.Fields(tags)
		a.Result = Result(res)
		a.Duration = time.Duration(durMs) * time.Millisecond
		a.AnsweredAt = fromMillis(atMs)
		out = append(out, a)
	}
	return out, rows.Err()
}

type scanner interface{ Scan(dest ...any) error }

func scanExam(r scanner) (Exam, error) {
	var (
		e        Exam
		started  int64
		finished sql.NullInt64
	)
	if err := r.Scan(&e.ID, &started, &finished, &e.Query, &e.Requested); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Exam{}, err
		}
		return Exam{}, fmt.Errorf("store: scan exam: %w", err)
	}
	e.StartedAt = fromMillis(started)
	if finished.Valid {
		e.FinishedAt = fromMillis(finished.Int64)
	}
	return e, nil
}

func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
