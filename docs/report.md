# Reports

`ankitool report` analyses the exams you have taken: how you score, whether
you are improving, which decks and tags are weakest, where the time goes and,
most importantly, which cards Anki thinks you know but you could not answer.

It reads only the exam database (`exams.db`, see `ANKITOOL_DB`). It never
contacts Anki, so Anki does not need to be running, and it never changes
anything. If the database does not exist yet, it reports that there are no
exams and does not create the file.

## Usage

```sh
ankitool report                      # the last 10 exams
ankitool report --last 0             # every exam
ankitool report --deck Redis         # only answers in Redis and its subdecks
ankitool report --exam 3             # exam 3, question by question
ankitool report --json               # the same report as JSON
```

| Flag | Default | Meaning |
|---|---|---|
| `--last N` | `10` | Analyse the N most recent exams. `0` means all. |
| `--deck NAME` | all decks | Only count answers in deck `NAME` and its subdecks (`Redis` matches `Redis::AOF`, not `Redistribution`), and only include exams with at least one such answer. With `--last`, the N most recent of those exams. |
| `--exam ID` | | Show one exam question by question: what you typed, the correct answer, the result and the time. Combines with `--deck`; cannot be combined with `--last`. |
| `--mature DAYS` | `21` | Card interval, in days, from which a card counts as mature (Anki's own threshold is 21). |
| `--json` | off | Write the report as indented JSON instead of text. |

Exit codes: `0` on success, also when there are no exams; `1` if the exam ID
does not exist or the database cannot be read; `2` for bad flags.

## Example

```
$ ankitool report
The 4 most recent exams

Answers  13: 6 correct, 2 partial, 4 wrong, 1 skipped
Score    58% over 12 graded answers
Time     9m15s in total; 43s average, 35s median per question
Trend    63% -> 50% -> 63% -> 50% (-13 points vs previous exam)

EXAMS (newest first)
ID  STARTED           ANS  SKIP  SCORE   TIME  AVG  QUERY
4*  2026-12-13 22:30    3     1    50%  1m40s  33s  deck:Redis OR deck:Docker
 3  2026-12-11 21:30    4     0    63%  3m10s  48s  deck:Redis is:due
 2  2026-12-09 20:30    2     0    50%  1m05s  33s  deck:Docker
 1  2026-12-07 19:30    4     0    63%  3m20s  50s  deck:Redis
* unfinished: interrupted or still running

KNOWN BUT MISSED (interval >= 21d, wrong or partial)
IVL  RESULT   EXAM  DECK                QUESTION
60d  wrong       4  Redis::Replication  What is PSYNC used for?
34d  wrong       3  Redis::Persistence  What does appendfsync everysec guarante…
28d  partial     3  Redis::Persistence  How does BGREWRITEAOF avoid blocking cl…
25d  partial     1  Redis::Persistence  How does BGREWRITEAOF avoid blocking cl…
22d  wrong       2  Docker::Builds      Why use multi-stage builds?
To review them, search in Anki's browser, tag the notes exam-weak and
study them in a filtered deck (search: tag:exam-weak):
  nid:1700000000001,1700000000002,1700000000004,1700000000006

REPEAT MISSES (wrong or partial in 2+ exams)
MISSED  IVL  DECK                QUESTION
2 of 3  30d  Redis::Persistence  How does BGREWRITEAOF avoid blocking clients?

WEAKEST DECKS
SCORE  ANS  MISSED  DECK
   0%    1       1  Docker::Builds
  50%    2       1  Redis::Data types
  60%    6       3  Redis::Persistence
  67%    3       1  Redis::Replication
 100%    1       0  Docker::Networking

WEAKEST TAGS
SCORE  ANS  MISSED  TAG
  50%    2       1  docker
  60%    6       3  persistence
  60%   11       5  redis
  67%    3       1  replication

SLOWEST QUESTIONS
 TIME  RESULT   EXAM  QUESTION
1m35s  partial     3  How does BGREWRITEAOF avoid blocking clients?
1m20s  partial     1  How does BGREWRITEAOF avoid blocking clients?
1m10s  wrong       4  What is PSYNC used for?
1m00s  wrong       1  When does a Redis hash switch from listpack to hashtable?
  50s  wrong       3  What does appendfsync everysec guarantee?
```

Exam IDs marked `*` were interrupted (or are still running); their answers
are counted like any other. A `–` means a value cannot be computed, such as
the score of an exam in which nothing was graded. Long text is cut with `…`;
the JSON output always has the full text and every row (the text tables show
at most 10).

```
$ ankitool report --exam 3
Exam 3, started 2026-12-11 21:30, finished 2026-12-11 21:38

Query    deck:Redis is:due
Answers  4: 2 correct, 1 partial, 1 wrong, 0 skipped
Score    63% over 4 graded answers
Time     3m10s in total; 48s average, 40s median per question

QUESTIONS
  1. wrong       50s  ivl 34d    KNOWN BUT MISSED  Redis::Persistence
     Q:       What does appendfsync everysec guarantee?
     typed:   No writes are lost; Redis fsyncs every second.
     correct: At most about one second of writes can be lost on a crash.
  2. partial   1m35s  ivl 28d    KNOWN BUT MISSED  Redis::Persistence
     Q:       How does BGREWRITEAOF avoid blocking clients?
     typed:   my answer to How does BGREWRITEAOF avoid blocking clients?
     correct: It forks; the child rewrites the AOF while the parent buffers new…
  3. correct     30s  ivl 12d    Redis::Data types
     Q:       When does a Redis hash switch from listpack to hashtable?
     typed:   my answer to When does a Redis hash switch from listpack to hasht…
     correct: When it exceeds hash-max-listpack-entries or -value.
  4. correct     15s  ivl 55d    Redis::Replication
     Q:       What is PSYNC used for?
     typed:   my answer to What is PSYNC used for?
     correct: Partial resynchronisation of a replica from the backlog.

KNOWN BUT MISSED (interval >= 21d, wrong or partial)
IVL  RESULT   EXAM  DECK                QUESTION
34d  wrong       3  Redis::Persistence  What does appendfsync everysec guarante…
28d  partial     3  Redis::Persistence  How does BGREWRITEAOF avoid blocking cl…
To review them, search in Anki's browser, tag the notes exam-weak and
study them in a filtered deck (search: tag:exam-weak):
  nid:1700000000001,1700000000002

WEAKEST DECKS
SCORE  ANS  MISSED  DECK
  25%    2       2  Redis::Persistence
 100%    1       0  Redis::Data types
 100%    1       0  Redis::Replication
```

## Metrics

### Score

Every answer is graded `correct`, `partial`, `wrong` or `skipped`.

```
score = (correct + 0.5 × partial) / (correct + partial + wrong)
```

Skipped questions are left out of the score (they are counted separately), so
skipping does not drag the score down, and the score of an exam with only
skipped questions is undefined (`–`, or `null` in JSON) rather than 0%. With
`--deck`, each exam's score only counts the answers in that deck.

### Trend

The score of each exam in the report, oldest to newest, and the change from
the previous exam in percentage points. Exams without a score are shown as
`–` and skipped over: the change compares the latest exam that has a score
with the scored exam before it.

### Known but missed

Answers to **mature** cards (interval at exam time ≥ `--mature`, 21 days by
default) that were graded wrong or partial. These are the most valuable
signal in the report. Anki believes you know these cards: it shows them only
every few weeks or months, because you kept pressing *Good* in reviews. Yet
asked to write the answer out, you could not. Usually that means the card is
recognised rather than recalled, or the front can be answered by a cue that
the exam question did not offer. Left alone, Anki will not show the card again
for weeks.

The interval is the one Anki had **at exam time**; ankitool copies it with
each answer, so later reviews do not change the report. Skipped answers are
not counted here (they are not graded), but they are listed in the exam view.

How to act on them:

1. Copy the `nid:...` search printed under the list into Anki's browser
   (*Browse*). It finds exactly the notes in the list.
2. Select all, then *Notes → Add Tags…* and add `exam-weak`.
3. *Tools → Create Filtered Deck*, search `tag:exam-weak`, and study it. A
   filtered deck does not lose the cards' place in their home decks.
4. While studying, fix the cards themselves: rewrite a front that can be
   answered by recognition, split a card that asks for too much, add the
   context the exam question lacked.
5. Remove the tag once you can write the answer again, and check the next
   report.

Rescheduling is left to you and Anki: ankitool never changes Anki's
scheduling (see [architecture](architecture.md)).

### Repeat misses

Cards graded wrong or partial in two or more **different** exams in the
report, with the number of exams they were missed in out of the number they
were asked in (`2 of 3`). These are cards that one round of review did not
fix; they often need rewriting or splitting rather than more reviews. The
deck, question and interval shown are from the card's most recent answer.

### Weakest decks and tags

Every answer grouped by its deck (the full name, such as
`Redis::Persistence`, not rolled up into parents) and by each of its note's
tags, with the number of answers (`ANS`), how many were wrong or partial
(`MISSED`) and the score. Sorted by score, lowest first; groups without a
score (only skipped answers) come last; ties are sorted by name. Deck and tag
names are copied at exam time, so renamed or deleted decks still appear under
their old names.

### Time

The total, average and median time per question, from showing the question
to grading it. Skipped questions count: the time was spent all the same. The
median is less sensitive to one long answer than the average. The five
slowest questions are listed; slow *and* correct answers are often cards you
know but whose answer is too long to recall in one go.

### Ordering

Every list has a fixed order, so two runs over the same data give the same
output: exams newest first (by start time, then ID); known-but-missed by
interval, highest first, then newest exam; repeat misses by the number of
exams missed, then card ID; slowest questions by time, then newest exam.

## JSON

`--json` writes one object. Field names are stable: they only change, if
ever, together with `schema_version`. Times are RFC 3339 in the local time
zone; durations are integer milliseconds; scores are fractions from 0 to 1.
Values that cannot be computed are `null`, never omitted and never `NaN`.
Lists are `[]` when empty, never `null`.

```json
{
  "schema_version": 1,
  "generated_at": "2026-12-14T09:00:00Z",
  "filter": { "last": 10, "deck": "", "exam_id": 0 },
  "mature_interval_days": 21,
  "totals": { "exams": 4, "answers": 13, "graded": 12, "correct": 6, "partial": 2,
              "wrong": 4, "skipped": 1, "score": 0.5833333333333334, "mature": 9, "total_ms": 555000 },
  "exams": [ { "id": 4, "started_at": "...", "finished_at": null, "finished": false, ... } ],
  "trend": { "points": [ { "exam_id": 1, "started_at": "...", "score": 0.625 } ], "change": -0.125 },
  "decks": [ { "name": "Docker::Builds", "answers": 1, "graded": 1, ..., "score": 0 } ],
  "tags": [ ... ],
  "time": { "questions": 13, "total_ms": 555000, "average_ms": 42692, "median_ms": 35000, "slowest": [ ... ] },
  "known_but_missed": [ { "exam_id": 4, "position": 3, "card_id": 4, ... } ],
  "repeat_misses": [ { "card_id": 2, "misses": 2, "exams": 3, ... } ]
}
```

### Top level

| Field | Type | Meaning |
|---|---|---|
| `schema_version` | int | Version of this layout, currently `1`. |
| `generated_at` | time | When the report was made. |
| `filter` | object | The query: `last` (0 = all), `deck` (`""` = all), `exam_id` (0 = summary view). |
| `mature_interval_days` | int | The `--mature` threshold. |
| `totals` | counts | Every answer in the report, plus `exams` (number of exams), `mature` (answers to mature cards, skipped included) and `total_ms`. |
| `exams` | list of exam | Newest first. |
| `trend` | object | `points`: `{exam_id, started_at, score}` per exam, oldest first; `change`: latest scored exam minus the scored exam before it, from -1 to 1, or `null`. |
| `decks` | list of group | One per deck, weakest first. |
| `tags` | list of group | One per tag, weakest first. Answers without tags are not in any group. |
| `time` | object | `questions`, `total_ms`, `average_ms`, `median_ms` (`null` without answers) and `slowest`, a list of question, slowest first. |
| `known_but_missed` | list of question | Mature cards graded wrong or partial, highest interval first. |
| `repeat_misses` | list of repeat miss | Most missed first. |
| `questions` | list of question | Only with `--exam`: every answer in exam order. Absent otherwise. |

### Counts

Shared by `totals`, every exam and every group.

| Field | Type | Meaning |
|---|---|---|
| `answers` | int | Questions shown, skipped included. |
| `graded` | int | `correct + partial + wrong`. |
| `correct`, `partial`, `wrong`, `skipped` | int | Answers by result. |
| `score` | number or null | `(correct + 0.5 × partial) / graded`; `null` when `graded` is 0. |

### Exam

Counts, plus:

| Field | Type | Meaning |
|---|---|---|
| `id` | int | Exam ID, for `--exam`. |
| `started_at` | time | When the exam started. |
| `finished_at` | time or null | `null` if interrupted or still running. |
| `finished` | bool | Whether the exam ran to the end. |
| `query` | string | The Anki search the cards were drawn from. |
| `requested` | int | How many questions were asked for. |
| `total_ms` | int | Time spent on the exam's questions. |
| `average_ms` | int or null | `total_ms / answers`; `null` without answers. |

### Group

Counts, plus `name`: the full deck name or the tag.

### Question

| Field | Type | Meaning |
|---|---|---|
| `exam_id`, `position` | int | The exam and the 1-based position in it. |
| `card_id`, `note_id` | int | Anki IDs. Search `cid:` or `nid:` in Anki's browser. |
| `deck` | string | Deck at exam time. |
| `tags` | list of string | Note tags at exam time, sorted. |
| `question`, `correct_answer` | string | Card text as plain text, copied at exam time. |
| `typed` | string | What was typed; empty when skipped. |
| `result` | string | `correct`, `partial`, `wrong` or `skipped`. |
| `duration_ms` | int | From showing the question to grading it. |
| `answered_at` | time | When it was graded. |
| `interval_days`, `reps`, `lapses` | int | The card's Anki state at exam time. A negative interval is a learning card (Anki stores it in seconds). |
| `mature` | bool | `interval_days >= mature_interval_days`. |
| `known_but_missed` | bool | Mature and graded wrong or partial. |

### Repeat miss

| Field | Type | Meaning |
|---|---|---|
| `card_id`, `note_id` | int | Anki IDs. |
| `deck`, `question` | string | From the card's most recent answer. |
| `misses` | int | Different exams in which it was wrong or partial (at least 2). |
| `exams` | int | Different exams in which it was asked. |
| `wrong`, `partial` | int | Answers with that result (a card asked twice in one exam counts twice here, once in `misses`). |
| `missed_exam_ids` | list of int | The exams it was missed in, oldest first. |
| `interval_days` | int | Interval at its most recent answer. |

### Examples with jq

```sh
# Note IDs of known-but-missed cards, ready for an Anki search
ankitool report --json | jq -r '[.known_but_missed[].note_id] | unique | "nid:" + join(",")'

# The weakest deck with at least five graded answers
ankitool report --last 0 --json | jq '[.decks[] | select(.graded >= 5)][0]'
```
