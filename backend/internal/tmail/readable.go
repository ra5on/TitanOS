package tmail

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// quoteDepth bounds the ">" in front of a line: nested quotes of a sender
// must not blow the text up.
const quoteDepth = 5

var hiddenStyle = regexp.MustCompile(`(?i)(^|[;\s])display\s*:\s*none`)

// readableText is the text of a (sanitized) HTML mail to quote or pass on.
// Other than htmlText (previews) it keeps quoted blocks, marked with ">",
// the lines and paragraphs as they show, and leaves out what does not show.
func readableText(doc string) string {
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		return ""
	}
	var w textWriter
	w.walk(root)
	return w.b.String()
}

// textWriter writes words; breaks, spaces and list marks before them wait
// until the next word, so that none is left over at the end.
type textWriter struct {
	b      strings.Builder
	breaks int
	space  bool
	mark   string
	quotes int
	pre    int
}

func (w *textWriter) block(breaks int) {
	w.breaks = max(w.breaks, breaks)
	w.space = false
}

func (w *textWriter) word(s string) {
	if w.b.Len() == 0 || w.breaks > 0 {
		if w.b.Len() > 0 {
			w.b.WriteString(strings.Repeat("\n", min(w.breaks, 2)))
		}
		if w.quotes > 0 {
			w.b.WriteString(strings.Repeat(">", min(w.quotes, quoteDepth)) + " ")
		}
		w.b.WriteString(w.mark)
		w.mark = ""
	} else if w.space {
		w.b.WriteByte(' ')
	}
	w.breaks, w.space = 0, false
	w.b.WriteString(s)
}

func (w *textWriter) text(s string) {
	if w.pre > 0 {
		for i, line := range strings.Split(rawText([]byte(s)), "\n") {
			if i > 0 {
				w.block(w.breaks + 1)
			}
			if strings.TrimSpace(line) != "" {
				w.word(line)
			} else if line != "" {
				w.space = true
			}
		}
		return
	}
	s = rawText([]byte(s))
	w.space = w.space || strings.TrimLeftFunc(s, unicode.IsSpace) != s
	for i, word := range strings.Fields(s) {
		w.space = w.space || i > 0
		w.word(word)
	}
	w.space = w.space || strings.TrimRightFunc(s, unicode.IsSpace) != s
}

func (w *textWriter) walk(n *html.Node) {
	if n.Type == html.TextNode {
		w.text(n.Data)
		return
	}
	breaks := 0
	if n.Type == html.ElementNode {
		switch n.DataAtom {
		case atom.Head, atom.Style, atom.Script, atom.Title, atom.Noscript, atom.Template, atom.Svg:
			return
		case atom.Br:
			w.block(w.breaks + 1)
			return
		case atom.Td, atom.Th:
			w.space = true
		case atom.Div, atom.Tr, atom.Li, atom.Dt, atom.Dd, atom.Table, atom.Center, atom.Address, atom.Hr, atom.Caption:
			breaks = 1
		case atom.P, atom.Blockquote, atom.Pre, atom.Ul, atom.Ol, atom.Dl, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			breaks = 2
		}
		if style, _ := attr(n, "style"); hiddenStyle.MatchString(style) {
			return
		}
		// titand's own warning behind a link (markLink) is not the sender's.
		if _, i := attr(n, "data-tmail-target"); i >= 0 {
			return
		}
	}
	if breaks > 0 {
		w.block(breaks)
	}
	quotes, pre := w.quotes, w.pre
	switch n.DataAtom {
	case atom.Li:
		w.mark = "- "
	case atom.Blockquote:
		w.quotes++
	case atom.Pre:
		w.pre++
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.walk(c)
	}
	w.quotes, w.pre = quotes, pre
	if n.DataAtom == atom.Li {
		w.mark = "" // an empty entry marks nothing after it
	}
	if breaks > 0 {
		w.block(breaks)
	}
}
