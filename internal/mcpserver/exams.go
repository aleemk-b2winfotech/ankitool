package mcpserver

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/store"
)

const (
	defaultExams = 5
	maxExams     = 50
	// maxMistakes bounds the wrong/partial questions listed per exam.
	maxMistakes = 20
)

type examResultsInput struct {
	Deck string `json:"deck,omitempty" jsonschema:"only exams with questions from this deck or its subdecks; counts then cover only that deck's questions"`
	Last int    `json:"last,omitempty" jsonschema:"how many recent exams to return: 1 to 50, default 5"`
}

type mistake struct {
	Position int    `json:"position" jsonschema:"1-based question number in the exam"`
	Result   string `json:"result" jsonschema:"wrong or partial"`
	CardID   int64  `json:"card_id"`
	Deck     string `json:"deck"`
	Question string `json:"question" jsonschema:"question text at exam time, at most 200 characters"`
	Typed    string `json:"typed" jsonschema:"what the user typed, at most 200 characters"`
}

type examSummary struct {
	ID       int64   `json:"id"`
	Date     string  `json:"date" jsonschema:"when the exam started (RFC 3339, UTC)"`
	Query    string  `json:"query" jsonschema:"Anki search the questions were drawn from"`
	Finished bool    `json:"finished" jsonschema:"false if the exam was interrupted"`
	Graded   int     `json:"graded" jsonschema:"answers graded correct, partial or wrong"`
	Correct  int     `json:"correct"`
	Partial  int     `json:"partial"`
	Wrong    int     `json:"wrong"`
	Skipped  int     `json:"skipped"`
	Score    float64 `json:"score" jsonschema:"percent of graded answers that were right, partial counting half; 0 when nothing was graded"`
	// Mistakes lists wrong and partial answers in question order.
	Mistakes     []mistake `json:"mistakes" jsonschema:"wrong and partial answers, at most 20"`
	MoreMistakes int       `json:"more_mistakes,omitempty" jsonschema:"wrong or partial answers not listed"`
}

type examResultsOutput struct {
	Exams []examSummary `json:"exams" jsonschema:"newest first; empty if no exams were taken"`
}

func (s *Server) examResults(ctx context.Context, _ *mcp.CallToolRequest, in examResultsInput) (*mcp.CallToolResult, examResultsOutput, error) {
	var zero examResultsOutput
	n, err := limit("last", in.Last, defaultExams, maxExams)
	if err != nil {
		return nil, zero, err
	}
	deck := strings.TrimSpace(in.Deck)
	out := examResultsOutput{Exams: []examSummary{}}
	if s.exams == nil {
		return nil, out, nil
	}

	var (
		exams   []store.Exam
		answers []store.Answer
	)
	if deck == "" {
		exams, err = s.exams.RecentExams(ctx, n)
		if err == nil && len(exams) > 0 {
			ids := make([]int64, len(exams))
			for i, e := range exams {
				ids[i] = e.ID
			}
			answers, err = s.exams.Answers(ctx, store.AnswerFilter{ExamIDs: ids})
		}
	} else {
		// The store cannot filter exams by deck, so take every exam and keep
		// the most recent ones that asked about the deck.
		exams, err = s.exams.RecentExams(ctx, 0)
		if err == nil && len(exams) > 0 {
			answers, err = s.exams.Answers(ctx, store.AnswerFilter{Deck: deck})
		}
	}
	if err != nil {
		return nil, zero, fmt.Errorf("reading the exam database failed: %w", err)
	}

	byExam := make(map[int64][]store.Answer)
	for _, a := range answers {
		byExam[a.ExamID] = append(byExam[a.ExamID], a)
	}
	for _, e := range exams {
		if len(out.Exams) == n {
			break
		}
		as := byExam[e.ID]
		if deck != "" && len(as) == 0 {
			continue
		}
		out.Exams = append(out.Exams, summarize(e, as))
	}
	return nil, out, nil
}

// summarize counts an exam's answers and lists its mistakes.
func summarize(e store.Exam, answers []store.Answer) examSummary {
	sum := examSummary{
		ID:       e.ID,
		Date:     rfc3339(e.StartedAt),
		Query:    e.Query,
		Finished: e.Finished(),
		Mistakes: []mistake{},
	}
	for _, a := range answers {
		switch a.Result {
		case store.Correct:
			sum.Correct++
		case store.Partial:
			sum.Partial++
		case store.Wrong:
			sum.Wrong++
		case store.Skipped:
			sum.Skipped++
		}
		if a.Result != store.Wrong && a.Result != store.Partial {
			continue
		}
		if len(sum.Mistakes) == maxMistakes {
			sum.MoreMistakes++
			continue
		}
		sum.Mistakes = append(sum.Mistakes, mistake{
			Position: a.Position,
			Result:   string(a.Result),
			CardID:   a.CardID,
			Deck:     a.Deck,
			Question: preview(a.Question, previewLen),
			Typed:    preview(a.Typed, previewLen),
		})
	}
	sum.Graded = sum.Correct + sum.Partial + sum.Wrong
	if sum.Graded > 0 {
		pct := (float64(sum.Correct) + float64(sum.Partial)/2) / float64(sum.Graded) * 100
		sum.Score = math.Round(pct*10) / 10
	}
	return sum
}
