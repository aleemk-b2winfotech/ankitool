package cardtext

import "testing"

func TestToText(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "  hello  ", "hello"},
		{"entities", "a &amp; b &lt;c&gt;&nbsp;d", "a & b <c> d"},
		{"br and div", "one<br>two<div>three</div>four", "one\ntwo\nthree\nfour"},
		{"list", "<ul><li>a</li><li>b</li></ul>", "- a\n- b"},
		{"image", `see <img src="x.png"> here`, "see [image] here"},
		{"drops script and textarea", `Q<textarea id=a></textarea><script>alert(1)</script><style>p{}</style>`, "Q"},
		{"pre keeps indentation", "<pre>func f() {\n    return 1\n}</pre>", "func f() {\n    return 1\n}"},
		{"collapses blank lines", "<p>a</p><p></p><p></p><p>b</p>", "a\nb"},
		{"inline spacing", "<b>bold</b> and <i>italic</i>", "bold and italic"},
		{"hr", "front<hr id=answer>back", "front\n---\nback"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToText(tc.in); got != tc.want {
				t.Errorf("ToText(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name     string
		noteType string
		fields   []string
		want     Kind
	}{
		{"basic", "Basic", []string{"What is AOF?", "Append-only file"}, KindText},
		{"cloze", "Cloze", []string{"Redis is {{c1::single-threaded}}", ""}, KindCloze},
		{"occlusion", "Image Occlusion", []string{"x"}, KindImageOcclusion},
		{"image only", "Basic", []string{`<img src="a.png">`, "answer"}, KindMedia},
		{"sound only", "Basic", []string{"[sound:a.mp3]"}, KindMedia},
		{"image with text", "Basic", []string{`Label this <img src="a.png">`, "x"}, KindText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.noteType, tc.fields...); got != tc.want {
				t.Errorf("Classify() = %v; want %v", got, tc.want)
			}
		})
	}
}
