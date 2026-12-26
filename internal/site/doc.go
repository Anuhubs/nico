package site

import (
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Block is one visible piece of content, in reading order.
type Block struct {
	Kind string // h1..h6, p, li, cell, quote
	Text string
}

// Doc is what a crawler that does not run JavaScript can see.
type Doc struct {
	Title, Description, Canonical, Lang, Robots string
	Blocks                                      []Block // main content only
	AllWords                                    int     // whole page, including navigation
	Links                                       []Link  // whole page
	MainLinks                                   []Link
	Tables, Lists, Quotes                       int
	Images, ImagesNoAlt                         int
	SchemaTypes                                 []string
	SchemaErrors                                int
	SameAs                                      int
	Author                                      string
	Published, Modified                         string
	Scripts                                     int
}

type Link struct{ URL, Text string }

var blockTags = map[string]bool{"p": true, "div": true, "section": true, "article": true, "main": true, "ul": true, "ol": true, "li": true,
	"table": true, "tr": true, "td": true, "th": true, "blockquote": true, "br": true, "hr": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"dl": true, "dt": true, "dd": true, "figure": true, "figcaption": true, "pre": true, "header": true, "footer": true, "nav": true, "aside": true, "form": true, "details": true, "summary": true, "body": true}
var skipTags = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true, "iframe": true, "select": true, "button": true}
var chromeTags = map[string]bool{"nav": true, "footer": true, "aside": true}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func find(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := find(c, tag); f != nil {
			return f
		}
	}
	return nil
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var w func(*html.Node)
	w = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			w(c)
		}
	}
	w(n)
	return squash(b.String())
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// Words counts words. Scripts written without spaces count two characters as one word.
func Words(s string) int {
	n, cjk := 0, 0
	for _, f := range strings.Fields(s) {
		latin := false
		for _, r := range f {
			if isCJK(r) {
				cjk++
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
				latin = true
			}
		}
		if latin {
			n++
		}
	}
	return n + (cjk+1)/2
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai)
}

// ParseHTML extracts a Doc.
func ParseHTML(r io.Reader, contentType string, base *url.URL) (*Doc, error) {
	cr, err := charset.NewReader(r, contentType)
	if err != nil {
		return nil, err
	}
	root, err := html.Parse(cr)
	if err != nil {
		return nil, err
	}
	d := &Doc{}
	if h := find(root, "html"); h != nil {
		d.Lang = attr(h, "lang")
	}
	if b := find(root, "base"); b != nil && base != nil {
		if u, err := base.Parse(attr(b, "href")); err == nil {
			base = u
		}
	}
	d.head(root)
	main := find(root, "main")
	if main == nil {
		main = find(root, "article")
	}
	var all, mainText *Doc
	all = &Doc{}
	all.walk(root, base, "p", false)
	for _, b := range all.Blocks {
		d.AllWords += Words(b.Text)
	}
	d.Links, d.Images, d.ImagesNoAlt = all.Links, all.Images, all.ImagesNoAlt
	mainText = &Doc{}
	if main != nil {
		mainText.walk(main, base, "p", false)
	}
	if main == nil || mainText.WordCount() < d.AllWords/5 {
		mainText = &Doc{}
		if b := find(root, "body"); b != nil {
			mainText.walk(b, base, "p", true)
		}
	}
	d.Blocks, d.MainLinks = mainText.Blocks, mainText.Links
	d.Tables, d.Lists, d.Quotes = mainText.Tables, mainText.Lists, mainText.Quotes
	// An h1 in a header outside main still counts.
	if !d.has("h1") {
		for _, b := range all.Blocks {
			if b.Kind == "h1" {
				d.Blocks = append([]Block{b}, d.Blocks...)
				break
			}
		}
	}
	return d, nil
}

func (d *Doc) has(kind string) bool {
	for _, b := range d.Blocks {
		if b.Kind == kind {
			return true
		}
	}
	return false
}

func (d *Doc) WordCount() int {
	n := 0
	for _, b := range d.Blocks {
		n += Words(b.Text)
	}
	return n
}

func (d *Doc) Text() string {
	var s []string
	for _, b := range d.Blocks {
		s = append(s, b.Text)
	}
	return strings.Join(s, "\n")
}

func (d *Doc) walk(n *html.Node, base *url.URL, kind string, skipChrome bool) {
	var buf strings.Builder
	flush := func(k string) {
		if t := squash(buf.String()); t != "" {
			d.Blocks = append(d.Blocks, Block{k, t})
		}
		buf.Reset()
	}
	var w func(*html.Node, string)
	w = func(n *html.Node, k string) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode {
			if skipTags[n.Data] || n.Data == "head" || (skipChrome && chromeTags[n.Data]) {
				return
			}
			for _, a := range n.Attr {
				if a.Key == "hidden" {
					return
				}
			}
			switch n.Data {
			case "a":
				if base != nil {
					if u, err := base.Parse(attr(n, "href")); err == nil && attr(n, "href") != "" && (u.Scheme == "http" || u.Scheme == "https") {
						u.Fragment = ""
						d.Links = append(d.Links, Link{u.String(), textOf(n)})
					}
				}
			case "img":
				d.Images++
				alt := false
				for _, a := range n.Attr {
					alt = alt || a.Key == "alt"
				}
				if !alt {
					d.ImagesNoAlt++
				}
			case "table":
				d.Tables++
			case "ul", "ol":
				d.Lists++
			case "blockquote":
				d.Quotes++
			}
			if blockTags[n.Data] {
				flush(k)
				nk := k
				switch n.Data {
				case "h1", "h2", "h3", "h4", "h5", "h6", "li":
					nk = n.Data
				case "blockquote":
					nk = "quote"
				case "td", "th":
					nk = "cell"
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					w(c, nk)
				}
				flush(nk)
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			w(c, k)
		}
	}
	w(n, kind)
	flush(kind)
}

func (d *Doc) head(root *html.Node) {
	seen := map[string]bool{}
	var w func(*html.Node)
	w = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "svg":
				return // an svg can hold its own <title>
			case "title":
				if d.Title == "" {
					d.Title = textOf(n)
				}
			case "meta":
				k := strings.ToLower(attr(n, "name") + attr(n, "property") + attr(n, "itemprop"))
				v := attr(n, "content")
				switch k {
				case "description":
					d.Description = v
				case "robots", "googlebot":
					d.Robots += "," + strings.ToLower(v)
				case "author", "article:author":
					set(&d.Author, v)
				case "article:published_time", "datepublished":
					set(&d.Published, v)
				case "article:modified_time", "datemodified", "og:updated_time":
					set(&d.Modified, v)
				}
			case "link":
				if strings.EqualFold(attr(n, "rel"), "canonical") {
					d.Canonical = attr(n, "href")
				}
			case "time":
				set(&d.Published, attr(n, "datetime"))
			case "script":
				if strings.HasPrefix(strings.ToLower(attr(n, "type")), "application/ld+json") {
					raw := ""
					if n.FirstChild != nil {
						raw = n.FirstChild.Data
					}
					var v any
					if json.Unmarshal([]byte(strings.TrimSpace(raw)), &v) != nil {
						d.SchemaErrors++
					} else {
						d.schema(v, seen)
					}
				} else {
					d.Scripts++
				}
			case "a":
				if d.Author == "" && strings.Contains(attr(n, "rel"), "author") {
					d.Author = textOf(n)
				}
			}
			if it := attr(n, "itemtype"); it != "" {
				d.addType(it[strings.LastIndexByte(it, '/')+1:], seen)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			w(c)
		}
	}
	w(root)
}

func set(p *string, v string) {
	if *p == "" {
		*p = v
	}
}

func (d *Doc) addType(t string, seen map[string]bool) {
	if t != "" && !seen[t] {
		seen[t] = true
		d.SchemaTypes = append(d.SchemaTypes, t)
	}
}

func (d *Doc) schema(v any, seen map[string]bool) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			d.schema(e, seen)
		}
	case map[string]any:
		for _, t := range list(x["@type"]) {
			d.addType(t, seen)
		}
		if n := len(list(x["sameAs"])); n > d.SameAs {
			d.SameAs = n
		}
		if s, ok := x["datePublished"].(string); ok {
			set(&d.Published, s)
		}
		if s, ok := x["dateModified"].(string); ok {
			set(&d.Modified, s)
		}
		if a := x["author"]; a != nil {
			if l, ok := a.([]any); ok && len(l) > 0 {
				a = l[0]
			}
			if m, ok := a.(map[string]any); ok {
				a = m["name"]
			}
			if s, ok := a.(string); ok {
				set(&d.Author, s)
			}
		}
		for k, e := range x {
			if k != "@context" {
				d.schema(e, seen)
			}
		}
	}
}

func list(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

var (
	mdHead  = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*$`)
	mdItem  = regexp.MustCompile(`^\s*(?:[-*+•]|\d+[.)])\s+(.+)$`)
	mdLink  = regexp.MustCompile(`!?\[([^\]]*)\]\(([^)\s]+)[^)]*\)`)
	mdRule  = regexp.MustCompile(`^[\s|:-]+$`)
	mdMarks = strings.NewReplacer("**", "", "__", "", "`", "")
)

// ParseText reads a pasted draft: plain text or Markdown.
func ParseText(s string) *Doc {
	d := &Doc{}
	var para []string
	flush := func() {
		if len(para) > 0 {
			d.Blocks = append(d.Blocks, Block{"p", squash(strings.Join(para, " "))})
			para = nil
		}
	}
	prev := ""
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		for _, m := range mdLink.FindAllStringSubmatch(line, -1) {
			if strings.HasPrefix(m[2], "http") {
				d.MainLinks = append(d.MainLinks, Link{m[2], m[1]})
			}
		}
		line = mdMarks.Replace(mdLink.ReplaceAllString(line, "$1"))
		t := strings.TrimSpace(line)
		kind := "p"
		switch {
		case t == "":
			flush()
			kind = ""
		case mdHead.MatchString(t):
			flush()
			m := mdHead.FindStringSubmatch(t)
			kind = "h" + string(rune('0'+len(m[1])))
			d.Blocks = append(d.Blocks, Block{kind, m[2]})
		case strings.HasPrefix(t, ">"):
			flush()
			kind = "quote"
			if prev != kind {
				d.Quotes++
			}
			d.Blocks = append(d.Blocks, Block{kind, strings.TrimSpace(strings.TrimLeft(t, "> "))})
		case strings.HasPrefix(t, "|"):
			flush()
			kind = "cell"
			if prev != kind {
				d.Tables++
			}
			if !mdRule.MatchString(t) {
				d.Blocks = append(d.Blocks, Block{kind, squash(strings.ReplaceAll(t, "|", " "))})
			}
		case mdItem.MatchString(line):
			flush()
			kind = "li"
			if prev != kind {
				d.Lists++
			}
			d.Blocks = append(d.Blocks, Block{kind, mdItem.FindStringSubmatch(line)[1]})
		default:
			para = append(para, t)
		}
		prev = kind
	}
	flush()
	for _, b := range d.Blocks {
		if b.Kind == "h1" {
			d.Title = b.Text
			break
		}
	}
	d.AllWords = d.WordCount()
	return d
}
