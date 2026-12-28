package notes

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Markdown turns a note into Markdown for the export (requirement U6): bold, italic, struck-through
// and lists keep their meaning, underline stays as <u>, monospace text gets backticks; colours,
// highlights and sizes are left out.
func Markdown(in string) string {
	root, err := html.Parse(strings.NewReader("<body>" + Clean(in) + "</body>"))
	if err != nil {
		return Text(in)
	}
	body := findBody(root)
	if body == nil {
		return Text(in)
	}
	var b strings.Builder
	md(&b, body, &mdState{})
	out := reBlank.ReplaceAllString(b.String(), "\n\n")
	return strings.TrimSpace(out) + "\n"
}

var reBlank = regexp.MustCompile(`\n[ \t]*\n(\s*\n)+`)

type mdState struct {
	lists []atom.Atom // the lists we are in
	nums  []int
}

func findBody(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == atom.Body {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if b := findBody(c); b != nil {
			return b
		}
	}
	return nil
}

func hasClass(n *html.Node, c string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" && strings.Contains(" "+a.Val+" ", " "+c+" ") {
			return true
		}
	}
	return false
}

func style(n *html.Node) string {
	for _, a := range n.Attr {
		if a.Key == "style" {
			return strings.ReplaceAll(strings.ToLower(a.Val), " ", "")
		}
	}
	return ""
}

var mdEscape = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, "`", "\\`", `[`, `\[`, `]`, `\]`, `<`, `&lt;`)

func inner(n *html.Node, st *mdState) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		md(&b, c, st)
	}
	return b.String()
}

// wrap puts marks around text, outside its spaces ("** x **" isn't bold in Markdown).
func wrap(s, open, close string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	i := strings.Index(s, t)
	return s[:i] + open + t + close + s[i+len(t):]
}

func md(b *strings.Builder, n *html.Node, st *mdState) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(mdEscape.Replace(strings.ReplaceAll(n.Data, "\u00a0", " ")))
		return
	case html.ElementNode:
	default:
		return
	}
	switch n.DataAtom {
	case atom.Br:
		b.WriteString("  \n")
	case atom.P, atom.Div:
		b.WriteString("\n\n" + strings.TrimSpace(inner(n, st)) + "\n\n")
	case atom.B, atom.Strong:
		b.WriteString(wrap(inner(n, st), "**", "**"))
	case atom.I, atom.Em:
		b.WriteString(wrap(inner(n, st), "*", "*"))
	case atom.S:
		b.WriteString(wrap(inner(n, st), "~~", "~~"))
	case atom.U:
		b.WriteString(wrap(inner(n, st), "<u>", "</u>"))
	case atom.Span:
		s, sty := inner(n, st), style(n)
		if hasClass(n, "mono") {
			s = wrap(strings.ReplaceAll(s, "\\`", "'"), "`", "`")
		}
		if strings.Contains(sty, "font-weight:bold") || strings.Contains(sty, "font-weight:700") {
			s = wrap(s, "**", "**")
		}
		if strings.Contains(sty, "font-style:italic") {
			s = wrap(s, "*", "*")
		}
		if strings.Contains(sty, "underline") {
			s = wrap(s, "<u>", "</u>")
		}
		b.WriteString(s)
	case atom.Ul, atom.Ol:
		st.lists = append(st.lists, n.DataAtom)
		st.nums = append(st.nums, 0)
		b.WriteString("\n\n")
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			md(b, c, st)
		}
		st.lists, st.nums = st.lists[:len(st.lists)-1], st.nums[:len(st.nums)-1]
		b.WriteString("\n\n")
	case atom.Li:
		depth := len(st.lists)
		mark := "- "
		if depth > 0 && st.lists[depth-1] == atom.Ol {
			st.nums[depth-1]++
			mark = itoa(st.nums[depth-1]) + ". "
		}
		pad := strings.Repeat("  ", max(depth-1, 0))
		text := strings.TrimSpace(reBlank.ReplaceAllString(inner(n, st), "\n"))
		text = strings.ReplaceAll(text, "\n\n", "\n")
		b.WriteString("\n" + pad + mark + strings.ReplaceAll(text, "\n", "\n"+pad+"  "))
	default:
		b.WriteString(inner(n, st))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
