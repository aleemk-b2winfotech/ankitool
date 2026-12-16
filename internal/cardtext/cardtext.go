// Package cardtext turns Anki card HTML into readable plain text for a
// terminal, and classifies cards that a text exam cannot show well.
package cardtext

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Kind says what a card mostly contains.
type Kind int

const (
	// KindText is ordinary text that a terminal can show.
	KindText Kind = iota
	// KindCloze has cloze deletions ({{c1::...}}).
	KindCloze
	// KindImageOcclusion is Anki's built-in image occlusion note type.
	KindImageOcclusion
	// KindMedia is a card whose content is only images or sound.
	KindMedia
)

func (k Kind) String() string {
	switch k {
	case KindText:
		return "text"
	case KindCloze:
		return "cloze"
	case KindImageOcclusion:
		return "image-occlusion"
	case KindMedia:
		return "media"
	}
	return "unknown"
}

var clozeRE = regexp.MustCompile(`\{\{c\d+::`)

// Classify decides the Kind of a card from its note type name and the raw
// HTML of its fields. fields[0] must be the question side: a card whose
// question is only images or sound is KindMedia even if its answer is text.
func Classify(noteType string, fields ...string) Kind {
	if strings.Contains(strings.ToLower(noteType), "image occlusion") {
		return KindImageOcclusion
	}
	for _, f := range fields {
		if clozeRE.MatchString(f) {
			return KindCloze
		}
	}
	if len(fields) > 0 {
		q := fields[0]
		lq := strings.ToLower(q)
		hasMedia := strings.Contains(lq, "<img") || strings.Contains(lq, "[sound:")
		if hasMedia && strings.TrimSpace(stripMedia(ToText(q))) == "" {
			return KindMedia
		}
	}
	return KindText
}

var soundRE = regexp.MustCompile(`\[sound:[^\]]*\]`)

func stripMedia(s string) string {
	s = soundRE.ReplaceAllString(s, "")
	return strings.ReplaceAll(s, ImagePlaceholder, "")
}

// ImagePlaceholder replaces <img> elements in text output.
const ImagePlaceholder = "[image]"

// ToText converts card HTML to plain text:
//   - block elements and <br> become line breaks;
//   - <pre> keeps its whitespace exactly;
//   - list items get a "- " prefix;
//   - <img> becomes [image];
//   - <script>, <style>, <textarea>, <input> and <button> are dropped;
//   - HTML entities are decoded;
//   - runs of blank lines collapse to one, and lines are trimmed.
func ToText(s string) string {
	if !strings.ContainsAny(s, "<&") {
		return tidy(s)
	}
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return tidy(s)
	}
	var w writer
	for _, n := range nodes {
		w.node(n, false)
	}
	return tidy(w.String())
}

type writer struct{ strings.Builder }

func (w *writer) newline() {
	if w.Len() > 0 && !strings.HasSuffix(w.String(), "\n") {
		w.WriteByte('\n')
	}
}

func (w *writer) node(n *html.Node, pre bool) {
	switch n.Type {
	case html.TextNode:
		if pre {
			w.WriteString(protectPre(n.Data))
		} else {
			w.WriteString(collapseSpace(n.Data))
		}
		return
	case html.ElementNode:
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			w.node(c, pre)
		}
		return
	}

	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Textarea, atom.Input, atom.Button, atom.Head:
		return
	case atom.Br:
		w.WriteByte('\n')
		return
	case atom.Img:
		w.WriteString(ImagePlaceholder)
		return
	case atom.Hr:
		w.newline()
		w.WriteString("---\n")
		return
	}

	block := isBlock(n.DataAtom)
	if block {
		w.newline()
	}
	if n.DataAtom == atom.Li {
		w.WriteString("- ")
	}
	isPre := pre || n.DataAtom == atom.Pre
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c, isPre)
	}
	if block {
		w.newline()
	}
}

func isBlock(a atom.Atom) bool {
	switch a {
	case atom.P, atom.Div, atom.Pre, atom.Li, atom.Ul, atom.Ol, atom.Table, atom.Tr,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Blockquote, atom.Section:
		return true
	}
	return false
}

var spaceRE = regexp.MustCompile(`[ \t\r\n\f\v]+`)

func collapseSpace(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	return spaceRE.ReplaceAllString(s, " ")
}

// Pre-formatted text must survive tidy's per-line trimming, so leading
// spaces are marked and restored afterwards.
const preSpace = "\x00"

func protectPre(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		trimmed := strings.TrimLeft(l, " \t")
		lead := l[:len(l)-len(trimmed)]
		lines[i] = strings.ReplaceAll(strings.ReplaceAll(lead, "\t", "    "), " ", preSpace) + trimmed
	}
	return strings.Join(lines, "\n")
}

func tidy(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.ReplaceAll(l, preSpace, " ")
		if l == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
