package notes

import "testing"

func TestMarkdown(t *testing.T) {
	cases := map[string]string{
		`<p>Where I <b>left off</b></p>`:                                     "Where I **left off**\n",
		`<p><i>slanted </i>and <u>under</u> and <s>gone</s></p>`:             "*slanted* and <u>under</u> and ~~gone~~\n",
		`<p>run <span class="mono">make test</span></p>`:                     "run `make test`\n",
		`<p>one</p><p>two<br>three</p>`:                                      "one\n\ntwo  \nthree\n",
		`<ul><li>a</li><li>b</li></ul>`:                                      "- a\n- b\n",
		`<ol><li>first</li><li>second</li></ol>`:                             "1. first\n2. second\n",
		`<p>a*b_c</p>`:                                                       "a\\*b\\_c\n",
		`<p><span style="color: red; font-weight: bold">red bold</span></p>`: "**red bold**\n",
		`<p>x<script>alert(1)</script>y</p>`:                                 "xy\n",
	}
	for in, want := range cases {
		if got := Markdown(in); got != want {
			t.Errorf("Markdown(%q) = %q, want %q", in, got, want)
		}
	}
}
