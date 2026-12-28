package notes

import (
	"bytes"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A note is HTML from the editor. Only what the editor makes is kept: paragraphs, line breaks, lists,
// bold, italic, underline, and spans with a size, a colour or a highlight. Everything else loses its
// tag (its text stays), and scripts, styles and embedded things go with their contents. No attribute
// but style and class="mono" survives, so nothing in a note can run in the window.

var keepTags = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Br: true, atom.B: true, atom.Strong: true, atom.I: true, atom.Em: true,
	atom.U: true, atom.Span: true, atom.Ul: true, atom.Ol: true, atom.Li: true, atom.S: true,
}

// dropWhole loses the element and everything in it.
var dropWhole = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Noscript: true,
	atom.Template: true, atom.Svg: true, atom.Math: true, atom.Head: true, atom.Title: true, atom.Textarea: true,
	atom.Select: true, atom.Button: true, atom.Input: true, atom.Form: true, atom.Img: true, atom.Video: true,
	atom.Audio: true, atom.Canvas: true, atom.Frame: true, atom.Frameset: true, atom.Link: true, atom.Meta: true,
	atom.Base: true,
}

var (
	reColor = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|rgba?\(\s*\d{1,3}\s*,\s*\d{1,3}\s*,\s*\d{1,3}\s*(,\s*[0-9.]+\s*)?\)|[a-zA-Z]{3,20})$`)
	reSize  = regexp.MustCompile(`^\d{1,2}(\.\d{1,2})?(px|em|rem|%)$|^(x-small|small|medium|large|x-large|xx-large)$`)
	reWord  = regexp.MustCompile(`^[a-z -]{1,40}$`)
)

// cleanStyle keeps the few properties the editor sets, each with a plain value.
func cleanStyle(s string) string {
	var out []string
	for _, decl := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		lv := strings.ToLower(v)
		if strings.ContainsAny(v, `\<>"'`) || strings.Contains(lv, "url") || strings.Contains(lv, "expression") {
			continue
		}
		switch k {
		case "color", "background-color":
			if reColor.MatchString(v) {
				out = append(out, k+": "+v)
			}
		case "font-size":
			if reSize.MatchString(lv) {
				out = append(out, k+": "+lv)
			}
		case "font-weight", "font-style", "text-decoration", "text-decoration-line":
			if reWord.MatchString(lv) || lv == "700" || lv == "400" || lv == "bold" {
				out = append(out, k+": "+lv)
			}
		}
	}
	return strings.Join(out, "; ")
}

// Clean returns the note with only what the editor makes.
func Clean(in string) string {
	body := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(in), body)
	if err != nil {
		return html.EscapeString(in)
	}
	var b bytes.Buffer
	for _, n := range nodes {
		write(&b, n)
	}
	return b.String()
}

func write(b *bytes.Buffer, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(html.EscapeString(n.Data))
		return
	case html.ElementNode:
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			write(b, c)
		}
		return
	}
	if dropWhole[n.DataAtom] {
		return
	}
	keep := keepTags[n.DataAtom]
	if keep {
		b.WriteString("<" + n.DataAtom.String())
		for _, a := range n.Attr {
			switch {
			case a.Namespace != "":
			case a.Key == "style":
				if st := cleanStyle(a.Val); st != "" {
					b.WriteString(` style="` + html.EscapeString(st) + `"`)
				}
			case a.Key == "class" && a.Val == "mono":
				b.WriteString(` class="mono"`)
			}
		}
		b.WriteString(">")
		if n.DataAtom == atom.Br {
			return
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		write(b, c)
	}
	if keep {
		b.WriteString("</" + n.DataAtom.String() + ">")
	}
}

// Text is the note's words without the markup, for a version's preview.
func Text(in string) string {
	z := html.NewTokenizer(strings.NewReader(in))
	var b strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.TextToken:
			b.Write(z.Text())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			b.WriteByte(' ')
		}
	}
}
