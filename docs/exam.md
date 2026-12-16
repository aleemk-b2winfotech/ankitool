# Exams

`ankitool exam` draws random cards from Anki and asks them as a written exam
in the terminal. You type an answer, reveal the correct one, and grade
yourself. Every answer is saved as soon as you grade it.

Exams never change Anki's scheduling: no card is answered, rescheduled,
suspended or edited. The only change an exam can make in Anki is adding the
`exam-weak` tag to notes, and only if you agree (see
[Weak cards](#weak-cards)).

## Usage

```sh
ankitool exam (--deck NAME | --query "ANKI SEARCH") [flags]
```

| Flag | Default | Meaning |
|---|---|---|
| `--deck NAME` | | Deck to draw from, subdecks included. |
| `--query "SEARCH"` | | An Anki search, in Anki's own syntax (see below). |
| `--count N` | `20` | Number of questions. |
| `--time DURATION` | none | Time for the whole exam, e.g. `45m`, `1h30m`. Without it there is no limit. |
| `--tag-weak MODE` | `ask` | After the exam, tag notes you got wrong or partly right with `exam-weak`: `ask`, `yes` or `no`. |
| `--seed N` | random | Seed for the random order. The same seed and the same matching cards give the same questions. |

At least one of `--deck` and `--query` is required. With both, the search is
`deck:"NAME" (QUERY)`: cards from that deck that also match the query.

`--query` is passed to Anki unchanged, so anything that works in Anki's
browser works here. Useful searches:

| Search | Cards |
|---|---|
| `prop:ivl>=21` | mature cards (interval of 21 days or more) |
| `rated:7:1` | cards you pressed *Again* on in the last 7 days |
| `tag:exam-weak` | notes tagged after earlier exams |
| `is:due` | cards due today |
| `-is:new` | cards you have studied at least once |
| `added:30` | cards added in the last 30 days |

See the [Anki manual on searching](https://docs.ankiweb.net/searching.html)
for the full syntax.

### Examples

```sh
ankitool exam --deck Redis                                 # 20 questions, 30 minutes
ankitool exam --deck "Go::Concurrency" --count 10 --time 15m
ankitool exam --deck Redis --query "prop:ivl>=21"          # only mature Redis cards
ankitool exam --query "rated:7:1"                          # this week's lapses, no time limit
ankitool exam --query "tag:exam-weak" --tag-weak no        # re-test weak cards
ankitool exam --deck Redis --seed 42                       # repeat an earlier question order
```

The exam needs an interactive terminal: it refuses to run with its input or
output redirected.

## Taking the exam

The top line shows your progress, the card's deck and the time, for example
`3/20 · Redis · 04:12 elapsed · 25:48 left`.

| Key | While answering | After revealing |
|---|---|---|
| typing, `Enter` | write your answer; `Enter` starts a new line | |
| `ctrl+s` or `ctrl+d` | reveal the correct answer | |
| `1` | | wrong |
| `2` | | partly right |
| `3` | | correct |
| `s` | | skip (not counted in the score) |
| `esc` or `ctrl+c` | quit | quit |

After revealing, your answer and the correct answer are shown side by side
when the terminal is at least 100 columns wide, and one above the other
otherwise.

When the time runs out the exam ends at once; a question you were still
working on is not saved. The final screen shows the score, the number of
correct, partial, wrong and skipped answers, the cards left out, and the time
taken. The same summary is printed when the exam closes, with the `--seed`
that repeats the question order.

The score is `(correct + 0.5 × partial) / graded`, where graded excludes
skipped questions.

If you quit early, the exam stays *unfinished* in the database. The answers
you graded before quitting are kept; reports can tell finished and unfinished
exams apart.

## Which cards are asked

The question and answer come from the note's fields, not from the card
template:

- the first card of a note (Anki's "Card 1") asks the first field and expects
  the second;
- the second card ("Card 2", e.g. the reverse card of *Basic (and reversed
  card)*) asks the second field and expects the first.

HTML is converted to plain text: line breaks and lists are kept, `<pre>`
code keeps its indentation, and images become `[image]`.

Some cards cannot be asked in a terminal. They are left out, and the final
screen counts them by reason:

| Reason | Cards |
|---|---|
| `cloze` | cloze deletions (`{{c1::...}}`) |
| `image-occlusion` | Anki's image occlusion notes |
| `media` | cards whose question is only an image or a sound |
| `unsupported-template` | notes with a single field, and cards other than the first two of a note |
| `empty` | cards whose question has no text |

Cards are shuffled and fetched from Anki in small batches until enough usable
questions are found, so the counts cover the cards looked at, not the whole
search. If fewer usable cards match than `--count`, the exam is shorter.

## Where results go

Every graded answer is written at once to the exam database
(`$ANKITOOL_DB`; see [Configuration](../README.md#configuration) for each
platform's default), together with a
copy of the question and correct answer, what you typed, the grade, how long
you took, and the card's interval, review count and lapses at that moment.
Old exams therefore stay readable after you edit or delete cards. Nothing is
written to Anki's collection.

Use [`ankitool report`](report.md) to analyse past exams.

## Weak cards

After an exam, ankitool can add the tag `exam-weak` to the notes you graded
wrong or partly right. With `--tag-weak ask` (the default) it asks first,
`yes` tags without asking, and `no` never tags. Tagging only adds a tag; it
does not touch scheduling, fields or other tags. Nothing is tagged if you quit
early.

To study those cards in Anki:

1. Tools → Create Filtered Deck.
2. Search: `tag:exam-weak`. Untick "Reschedule cards based on my answers in
   this deck" if you do not want these reviews to affect scheduling.
3. Rebuild the deck whenever you want a fresh set.

Re-test them with `ankitool exam --query "tag:exam-weak"`. Once a note is no
longer weak, remove the tag in Anki's browser (Notes → Remove Tags).
