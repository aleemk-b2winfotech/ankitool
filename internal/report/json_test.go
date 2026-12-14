package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWriteJSONGolden(t *testing.T) {
	r := fixtureReport(Options{Now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)})
	r.Filter = Filter{Last: 10}
	var b bytes.Buffer
	if err := WriteJSON(&b, r); err != nil {
		t.Fatal(err)
	}
	golden(t, "summary.json", b.String())
}

func TestWriteJSONRoundTrip(t *testing.T) {
	r := fixtureReport(Options{Questions: true, Now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)})
	r.Filter = Filter{ExamID: 1}
	var b bytes.Buffer
	if err := WriteJSON(&b, r); err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Questions) != 9 || back.Totals.Answers != 9 || back.Filter.ExamID != 1 || back.Exams[3].FinishedAt == nil {
		t.Errorf("round trip lost data: %+v", back)
	}
}

func TestWriteJSONKeepsHTMLCharacters(t *testing.T) {
	r := Build(nil, nil, Options{})
	r.Filter.Deck = "a<b>&c"
	var b bytes.Buffer
	if err := WriteJSON(&b, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"deck": "a<b>&c"`) {
		t.Errorf("HTML characters escaped: %s", b.String())
	}
}

type failWriter struct{}

var errWrite = errors.New("write failed")

func (failWriter) Write([]byte) (int, error) { return 0, errWrite }

func TestWriteErrors(t *testing.T) {
	r := fixtureReport(Options{})
	if err := WriteJSON(failWriter{}, r); !errors.Is(err, errWrite) {
		t.Errorf("WriteJSON err = %v", err)
	}
	if err := WriteText(failWriter{}, r); !errors.Is(err, errWrite) {
		t.Errorf("WriteText err = %v", err)
	}
}
