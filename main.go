package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	htmltemplate "html/template"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/gomarkdown/markdown"
	"github.com/gomarkdown/markdown/ast"
	"github.com/gomarkdown/markdown/parser"
	"github.com/tdewolff/minify/v2"
	"github.com/tdewolff/minify/v2/css"
	"github.com/tdewolff/minify/v2/js"
	"gopkg.in/yaml.v2"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	mdhtml "github.com/gomarkdown/markdown/html"
	minifyhtml "github.com/tdewolff/minify/v2/html"
)

// siteName is appended to page titles shown in the browser tab.
const siteName = "Stanislav Gatev"

// siteURL is the site's public address, used for absolute links in the feed.
const siteURL = "https://blog.sgatev.com"

const (
	genDir       = "gen"
	postsDir     = "posts"
	templatesDir = "templates"
	fontsDir     = "fonts"
)

var (
	htmlCodeFormatter *chromahtml.Formatter
	highlightStyle    *chroma.Style
)

type metadata struct {
	Title string    `yaml:"title"`
	Date  time.Time `yaml:"date"`
}

func extractMetadata(content []byte) (*metadata, []byte, error) {
	// Front matter must open the file. Split only on the first two
	// delimiters so that "---" in the body (e.g. a horizontal rule) is kept.
	if !bytes.HasPrefix(content, []byte("---")) {
		return nil, nil, fmt.Errorf("missing front matter")
	}
	parts := bytes.SplitN(content, []byte("---"), 3)
	if len(parts) != 3 {
		return nil, nil, fmt.Errorf("unterminated front matter")
	}

	var meta metadata
	if err := yaml.Unmarshal(parts[1], &meta); err != nil {
		return nil, nil, err
	}

	return &meta, parts[2], nil
}

type post struct {
	Title   string
	Path    string
	Date    time.Time
	Content string
}

func renderTitle(w io.Writer, entering bool) {
	if entering {
		io.WriteString(w, "<h1>")
	} else {
		io.WriteString(w, "</h1>")
		io.WriteString(w, "<hr />")
	}
}

func htmlCodeHighlight(w io.Writer, source, lang string) error {
	l := lexers.Get(lang)
	if l == nil {
		l = lexers.Analyse(source)
	}
	if l == nil {
		l = lexers.Fallback
	}
	l = chroma.Coalesce(l)

	it, err := l.Tokenise(nil, source)
	if err != nil {
		return err
	}
	return htmlCodeFormatter.Format(w, highlightStyle, it)
}

// renderCode writes a highlighted code block. If highlighting fails, it logs
// a warning and falls back to a plain, escaped code block, so the post still
// shows the code.
func renderCode(w io.Writer, codeBlock *ast.CodeBlock) {
	source := string(codeBlock.Literal)
	lang := string(codeBlock.Info)

	// Highlight into a buffer so a failure doesn't leave partial output.
	var buf bytes.Buffer
	if err := htmlCodeHighlight(&buf, source, lang); err != nil {
		log.Printf("warning: highlighting %q code block: %v", lang, err)
		io.WriteString(w, "<pre><code>")
		htmltemplate.HTMLEscape(w, codeBlock.Literal)
		io.WriteString(w, "</code></pre>")
		return
	}
	w.Write(buf.Bytes())
}

func mdToHtmlRenderHook(
	w io.Writer, node ast.Node, entering bool) (ast.WalkStatus, bool) {

	if heading, ok := node.(*ast.Heading); ok {
		if heading.Level == 1 {
			renderTitle(w, entering)
			return ast.GoToNext, true
		}
	} else if code, ok := node.(*ast.CodeBlock); ok {
		renderCode(w, code)
		return ast.GoToNext, true
	}
	return ast.GoToNext, false
}

func markdownToHtml(md []byte) []byte {
	// A gomarkdown parser must not be reused, so make a new one per document.
	p := parser.NewWithExtensions(
		parser.CommonExtensions |
			parser.AutoHeadingIDs |
			parser.NoEmptyLineBeforeBlock |
			parser.Footnotes)
	doc := p.Parse(md)

	return markdown.Render(doc, mdhtml.NewRenderer(mdhtml.RendererOptions{
		Flags:          mdhtml.CommonFlags | mdhtml.HrefTargetBlank,
		RenderNodeHook: mdToHtmlRenderHook,
	}))
}

// executor is implemented by both html/template and text/template templates.
type executor interface {
	Execute(w io.Writer, data any) error
}

type renderer struct {
	m *minify.M
}

func newRenderer() *renderer {
	m := minify.New()
	m.AddFunc("text/css", css.Minify)
	m.Add("text/html", &minifyhtml.Minifier{
		KeepEndTags: true,
	})
	// Standalone .js files and inline <script> elements in HTML.
	m.AddFuncRegexp(
		regexp.MustCompile("^(application|text)/(x-)?(java|ecma)script$"), js.Minify)
	return &renderer{m: m}
}

// render executes templ with args, minifies the result as mediatype and
// writes it to path.
func (r *renderer) render(
	path, mediatype string, templ executor, args any) error {

	var buf bytes.Buffer
	if err := templ.Execute(&buf, args); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	minified, err := r.m.Bytes(mediatype, buf.Bytes())
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	return os.WriteFile(path, minified, 0644)
}

// parsePage parses the shared layout together with the page template that
// defines its "article" block. Executing the result renders the full page.
func parsePage(name string) *htmltemplate.Template {
	return htmltemplate.Must(htmltemplate.ParseFiles(
		filepath.Join(templatesDir, "layout.html"),
		filepath.Join(templatesDir, name)))
}

func copyDir(dst, src string) error {
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		content, err := os.ReadFile(filepath.Join(src, entry.Name()))
		if err != nil {
			return err
		}
		err = os.WriteFile(filepath.Join(dst, entry.Name()), content, 0644)
		if err != nil {
			return err
		}
	}
	return nil
}

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string      `xml:"title"`
	Link        string      `xml:"link"`
	Description string      `xml:"description"`
	Language    string      `xml:"language"`
	Self        rssSelfLink `xml:"atom:link"`
	Items       []rssItem   `xml:"item"`
}

// rssSelfLink is the feed's own address, which feed validators expect.
type rssSelfLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	GUID        rssGUID `xml:"guid"`
	PubDate     string  `xml:"pubDate"`
	Description string  `xml:"description"`
}

type rssGUID struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

// writeFeed writes an RSS 2.0 feed of posts, newest first, with each post's
// full content so it can be read in a feed reader.
func writeFeed(path string, posts []post) error {
	feed := rssFeed{
		Version: "2.0",
		Atom:    "http://www.w3.org/2005/Atom",
		Channel: rssChannel{
			Title:       siteName,
			Link:        siteURL + "/",
			Description: "Essays by " + siteName,
			Language:    "en-us",
			Self: rssSelfLink{
				Href: siteURL + "/feed.xml",
				Rel:  "self",
				Type: "application/rss+xml",
			},
		},
	}
	for _, p := range posts {
		link := siteURL + "/" + p.Path
		feed.Channel.Items = append(feed.Channel.Items, rssItem{
			Title:       p.Title,
			Link:        link,
			GUID:        rssGUID{IsPermaLink: true, Value: link},
			PubDate:     p.Date.Format(time.RFC1123Z),
			Description: p.Content,
		})
	}

	out, err := xml.MarshalIndent(feed, "", "  ")
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	out = append([]byte(xml.Header), out...)
	return os.WriteFile(path, out, 0644)
}

func main() {
	r := newRenderer()

	htmlCodeFormatter = chromahtml.New(
		chromahtml.WithClasses(true),
		chromahtml.TabWidth(2))
	if htmlCodeFormatter == nil {
		log.Fatal("chroma: couldn't create HTML formatter")
	}

	const highlightStyleName = "bw"
	highlightStyle = styles.Get(highlightStyleName)
	if highlightStyle == nil {
		log.Fatalf("chroma: couldn't find style '%s'", highlightStyleName)
	}

	if err := os.RemoveAll(genDir); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(genDir, 0755); err != nil {
		log.Fatal(err)
	}

	currentYear := time.Now().Year()

	// Posts
	postFiles, err := os.ReadDir(postsDir)
	if err != nil {
		log.Fatal(err)
	}

	postTempl := parsePage("post.html")
	var posts []post
	for _, postFile := range postFiles {
		if postFile.IsDir() || filepath.Ext(postFile.Name()) != ".md" {
			continue
		}
		slug := strings.TrimSuffix(postFile.Name(), ".md")

		in := filepath.Join(postsDir, postFile.Name())
		md, err := os.ReadFile(in)
		if err != nil {
			log.Fatal(err)
		}

		meta, md, err := extractMetadata(md)
		if err != nil {
			log.Fatalf("%s: %v", in, err)
		}

		content := string(markdownToHtml(md))
		posts = append(posts, post{
			Title:   meta.Title,
			Path:    slug,
			Date:    meta.Date,
			Content: content,
		})

		out := filepath.Join(genDir, slug+".html")
		args := struct {
			Content     htmltemplate.HTML
			CurrentYear int
			Date        time.Time
			PageTitle   string
			Title       string
		}{
			// Posts are trusted input, written by the site's author.
			Content:     htmltemplate.HTML(content),
			CurrentYear: currentYear,
			Date:        meta.Date,
			PageTitle:   meta.Title + " · " + siteName,
			Title:       meta.Title,
		}
		if err := r.render(out, "text/html", postTempl, args); err != nil {
			log.Fatal(err)
		}
	}
	sort.Slice(posts, func(i, j int) bool { return posts[i].Date.After(posts[j].Date) })

	// index.html
	{
		out := filepath.Join(genDir, "index.html")
		args := struct {
			CurrentYear int
			PageTitle   string
			Posts       []post
			Title       string
		}{
			CurrentYear: currentYear,
			PageTitle:   "Essays · " + siteName,
			Posts:       posts,
			Title:       "Essays",
		}
		if err := r.render(out, "text/html", parsePage("index.html"), args); err != nil {
			log.Fatal(err)
		}
	}

	// feed.xml
	if err := writeFeed(filepath.Join(genDir, "feed.xml"), posts); err != nil {
		log.Fatal(err)
	}

	// 404.html
	{
		out := filepath.Join(genDir, "404.html")
		args := struct {
			CurrentYear int
			PageTitle   string
			Title       string
		}{
			CurrentYear: currentYear,
			PageTitle:   "Oops!",
			Title:       "Oops!",
		}
		if err := r.render(out, "text/html", parsePage("404.html"), args); err != nil {
			log.Fatal(err)
		}
	}

	// layout.css (text/template: html/template's escaping is for HTML only)
	{
		var codeHighlightStyle strings.Builder
		if err := htmlCodeFormatter.WriteCSS(&codeHighlightStyle, highlightStyle); err != nil {
			log.Fatal(err)
		}

		out := filepath.Join(genDir, "layout.css")
		templ := texttemplate.Must(texttemplate.ParseFiles(
			filepath.Join(templatesDir, "layout.css")))
		args := struct {
			CodeHighlightStyle string
		}{
			CodeHighlightStyle: codeHighlightStyle.String(),
		}
		if err := r.render(out, "text/css", templ, args); err != nil {
			log.Fatal(err)
		}
	}

	// dark-mode.js
	{
		out := filepath.Join(genDir, "dark-mode.js")
		templ := texttemplate.Must(texttemplate.ParseFiles(
			filepath.Join(templatesDir, "dark-mode.js")))
		if err := r.render(out, "text/javascript", templ, nil); err != nil {
			log.Fatal(err)
		}
	}

	// fonts
	if err := copyDir(filepath.Join(genDir, fontsDir), fontsDir); err != nil {
		log.Fatal(err)
	}
}
