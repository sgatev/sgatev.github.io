package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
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
	Title string
	Path  string
	Date  time.Time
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

func renderCode(w io.Writer, codeBlock *ast.CodeBlock) {
	htmlCodeHighlight(w, string(codeBlock.Literal), string(codeBlock.Info))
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

type htmlRenderer struct {
	m *minify.M
}

func (p *htmlRenderer) renderHtml(
	path string, templ *template.Template, args any) error {

	var s strings.Builder
	if err := templ.Execute(&s, args); err != nil {
		return err
	}

	ms, err := p.m.String("text/html", s.String())
	if err != nil {
		return err
	}

	return os.WriteFile(path, []byte(ms), 0644)
}

func (p *htmlRenderer) renderCss(
	path string, templ *template.Template, args any) error {

	var s strings.Builder
	if err := templ.Execute(&s, args); err != nil {
		return err
	}

	ms, err := p.m.String("text/css", s.String())
	if err != nil {
		return err
	}

	return os.WriteFile(path, []byte(ms), 0644)
}

func (p *htmlRenderer) renderJs(
	path string, templ *template.Template, args any) error {

	var s strings.Builder
	if err := templ.Execute(&s, args); err != nil {
		return err
	}

	ms, err := p.m.String("text/js", s.String())
	if err != nil {
		return err
	}

	return os.WriteFile(path, []byte(ms), 0644)
}

func makeHtmlRenderer() *htmlRenderer {
	p := &htmlRenderer{}

	p.m = minify.New()
	p.m.AddFunc("text/css", css.Minify)
	p.m.Add("text/html", &minifyhtml.Minifier{
		KeepEndTags: true,
	})
	p.m.AddFunc("text/js", js.Minify)
	// Inline <script> elements in HTML.
	p.m.AddFuncRegexp(
		regexp.MustCompile("^(application|text)/(x-)?(java|ecma)script$"), js.Minify)

	return p
}

func makePostTemplate(layoutTempl *template.Template) *template.Template {
	return layoutTempl.Lookup("layout.html")
}

func main() {
	r := makeHtmlRenderer()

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

	const genDir = "gen"
	if err := os.RemoveAll(genDir); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(genDir, 0755); err != nil {
		log.Fatal(err)
	}

	const postsDir = "posts"
	postFiles, err := os.ReadDir(postsDir)
	if err != nil {
		log.Fatal(err)
	}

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
			log.Fatal(err)
		}

		posts = append(posts, post{
			Title: meta.Title,
			Path:  slug,
			Date:  meta.Date,
		})

		p := parser.NewWithExtensions(
			parser.CommonExtensions |
				parser.AutoHeadingIDs |
				parser.NoEmptyLineBeforeBlock |
				parser.Footnotes)
		doc := p.Parse(md)

		html := markdown.Render(doc, mdhtml.NewRenderer(mdhtml.RendererOptions{
			Flags:          mdhtml.CommonFlags | mdhtml.HrefTargetBlank,
			RenderNodeHook: mdToHtmlRenderHook,
		}))

		out := filepath.Join(genDir, slug+".html")
		templ := makePostTemplate(template.Must(template.ParseFiles(
			"templates/post.html",
			"templates/layout.html",
			"templates/layout.css")))
		args := struct {
			Content     string
			CurrentYear int
			Date        time.Time
			Title       string
		}{
			Content:     string(html),
			CurrentYear: time.Now().Year(),
			Date:        meta.Date,
			Title:       meta.Title,
		}
		if err := r.renderHtml(out, templ, args); err != nil {
			log.Fatal(err)
		}
	}
	sort.Slice(posts, func(i, j int) bool { return posts[i].Date.After(posts[j].Date) })

	// index.html
	{
		out := filepath.Join(genDir, "index.html")
		templ := template.Must(template.ParseFiles(
			"templates/layout.html", "templates/index.html"))
		args := struct {
			CurrentYear int
			Posts       []post
			Title       string
		}{
			CurrentYear: time.Now().Year(),
			Posts:       posts,
			Title:       "Index",
		}
		if err := r.renderHtml(out, templ, args); err != nil {
			log.Fatal(err)
		}
	}

	// 404.html
	{
		out := filepath.Join(genDir, "404.html")
		templ := template.Must(template.ParseFiles(
			"templates/layout.html", "templates/404.html"))
		args := struct {
			CurrentYear int
			Title       string
		}{
			CurrentYear: time.Now().Year(),
			Title:       "Oops!",
		}
		if err := r.renderHtml(out, templ, args); err != nil {
			log.Fatal(err)
		}
	}

	// layout.css
	{
		var codeHighlightStyle strings.Builder
		htmlCodeFormatter.WriteCSS(&codeHighlightStyle, highlightStyle)

		out := filepath.Join(genDir, "layout.css")
		templ := template.Must(template.ParseFiles(
			"templates/layout.css"))
		args := struct {
			CodeHighlightStyle string
		}{
			CodeHighlightStyle: codeHighlightStyle.String(),
		}
		if err := r.renderCss(out, templ, args); err != nil {
			log.Fatal(err)
		}
	}

	// dark-mode.js
	{
		out := filepath.Join(genDir, "dark-mode.js")
		templ := template.Must(template.ParseFiles(
			"templates/dark-mode.js"))
		if err := r.renderJs(out, templ, struct{}{}); err != nil {
			log.Fatal(err)
		}
	}

	// fonts
	{
		out := filepath.Join(genDir, "fonts")
		if err := os.Mkdir(out, 0755); err != nil {
			log.Fatal(err)
		}

		files, err := os.ReadDir("fonts")
		if err != nil {
			log.Fatal(err)
		}
		for _, file := range files {
			content, err := os.ReadFile("fonts/" + file.Name())
			if err != nil {
				log.Fatal(err)
			}

			err = os.WriteFile(out+"/"+file.Name(), content, 0755)
			if err != nil {
				log.Fatal(err)
			}
		}
	}
}
