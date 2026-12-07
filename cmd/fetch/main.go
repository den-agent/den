// Command fetch gets a URL, the way a model reads the web: a page as
// Markdown, its main text without the menus, scripts and styles around
// it; JSON, text and XML as they are; any other file saved in the current
// directory. It goes through the egress proxy like any program in the
// sandbox (HTTPS_PROXY), so a host the turn does not allow fails as it
// does for curl.
//
//	fetch [-raw] [-o file] <url>
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	readability "codeberg.org/readeck/go-readability/v2"
	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/strikethrough"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// maxBody is the most of a response that is read, and timeout how long a
// fetch may take.
const (
	maxBody = 20 << 20
	timeout = 2 * time.Minute
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, http.DefaultClient))
}

// run is F-EGR-04: it fetches the URL args name and returns the exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, client *http.Client) int {
	// 1.
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	raw := fs.Bool("raw", false, "print the body as it came, without making a page Markdown")
	out := fs.String("o", "", "save the body as it came to this file, and print where")
	if err := fs.Parse(args); err != nil {
		return 2 // E1
	}
	if fs.NArg() != 1 { // E1
		_, _ = fmt.Fprintln(stderr, msgUsage)
		return 2
	}
	target := fs.Arg(0)
	if !strings.Contains(target, "://") {
		target = "https://" + target
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" { // E2
		_, _ = fmt.Fprintln(stderr, msgBadURL(fs.Arg(0)))
		return 2
	}

	// 2.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), http.NoBody)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fetch:", err)
		return 1 // E3
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; fetch)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,text/*;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fetch:", err)
		return 1 // E3
	}
	defer func() { _ = resp.Body.Close() }()
	// 3.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "fetch:", err)
		return 1 // E5
	}
	cut := len(body) > maxBody
	if cut { // A5
		body = body[:maxBody]
	}
	code := 0
	if resp.StatusCode >= 400 { // E4
		_, _ = fmt.Fprintln(stderr, msgStatus(resp.Status))
		code = 1
	}
	final := resp.Request.URL
	ctype := resp.Header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(ctype)

	switch {
	case *out != "": // A4
		if werr := os.WriteFile(*out, body, 0o644); werr != nil {
			_, _ = fmt.Fprintln(stderr, "fetch:", werr)
			return 1 // E5
		}
		_, _ = fmt.Fprintln(stdout, msgSaved(len(body), media, *out))
	case !textual(media, body): // A3
		name := saveName(final)
		if werr := os.WriteFile(name, body, 0o644); werr != nil {
			_, _ = fmt.Fprintln(stderr, "fetch:", werr)
			return 1 // E5
		}
		_, _ = fmt.Fprintln(stdout, msgSaved(len(body), media, name))
	case *raw || !isHTML(media, body): // A2
		_, _ = stdout.Write(decode(body, ctype))
	default: // 4.
		_, _ = io.WriteString(stdout, page(decode(body, ctype), final))
	}
	if cut {
		_, _ = fmt.Fprintln(stderr, msgCut(maxBody))
	}
	return code
}

// textual reports whether a body is text the model can read: by its type,
// or, with none, by its bytes.
func textual(media string, body []byte) bool {
	switch {
	case strings.HasPrefix(media, "text/"), media == "application/json", media == "application/xml",
		media == "application/javascript", media == "application/xhtml+xml",
		strings.HasSuffix(media, "+json"), strings.HasSuffix(media, "+xml"):
		return true
	case media == "" || media == "application/octet-stream":
		return !bytes.ContainsRune(body[:min(len(body), 8<<10)], 0) && http.DetectContentType(body) != "application/octet-stream"
	default:
		return false
	}
}

func isHTML(media string, body []byte) bool {
	if media == "text/html" || media == "application/xhtml+xml" {
		return true
	}
	return media == "" && strings.HasPrefix(http.DetectContentType(body), "text/html")
}

// decode turns a body into UTF-8 by its declared or detected charset.
func decode(body []byte, ctype string) []byte {
	r, err := charset.NewReader(bytes.NewReader(body), ctype)
	if err != nil {
		return body
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return body
	}
	return out
}

// page is an HTML page as the model reads it: its title and URL, then
// its main content as Markdown, or the whole page's when no main content
// is found. It is F-EGR-04's step 4.
func page(body []byte, final *url.URL) string {
	// 4.
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return string(body) // A1
	}
	title := ""
	var md []byte
	if art, aerr := readability.FromDocument(cloneDoc(body), final); aerr == nil && art.Node != nil {
		title = art.Title()
		absolute(art.Node, final)
		md, err = markdown(art.Node)
	}
	if len(bytes.TrimSpace(md)) == 0 || err != nil { // A1
		absolute(doc, final)
		md, err = markdown(doc)
		if err != nil {
			return string(body)
		}
	}
	var b strings.Builder
	if title != "" {
		b.WriteString("# " + title + "\n")
	}
	b.WriteString(final.String() + "\n\n")
	b.Write(bytes.TrimSpace(md))
	b.WriteString("\n")
	return b.String()
}

// markdown converts n with tables and strikethrough, which the converter's
// default (CommonMark) leaves as run-together text.
func markdown(n *html.Node) ([]byte, error) {
	conv := converter.NewConverter(converter.WithPlugins(
		base.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
		strikethrough.NewStrikethroughPlugin(),
	))
	return conv.ConvertNode(n)
}

// absolute makes every link and image of n absolute against the page's
// URL, and drops links' titles, which repeat what the text says.
func absolute(n *html.Node, page *url.URL) {
	if n.Type == html.ElementNode {
		attrs := n.Attr[:0]
		for _, a := range n.Attr {
			switch {
			case a.Key == "title" && n.Data == "a":
				continue
			case a.Key == "href" || a.Key == "src":
				if ref, err := url.Parse(strings.TrimSpace(a.Val)); err == nil {
					a.Val = page.ResolveReference(ref).String()
				}
			default:
			}
			attrs = append(attrs, a)
		}
		n.Attr = attrs
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		absolute(c, page)
	}
}

// cloneDoc parses the page again: readability changes the tree it reads.
func cloneDoc(body []byte) *html.Node {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return &html.Node{Type: html.DocumentNode}
	}
	return doc
}

// saveName is the file a body that is not text is saved to: the URL's
// last part, or "download", numbered when it is taken.
func saveName(u *url.URL) string {
	name := path.Base(u.Path)
	if name == "/" || name == "." || name == "" {
		name = "download"
	}
	name = filepath.Base(filepath.Clean(name))
	try := name
	ext := filepath.Ext(name)
	for i := 2; ; i++ {
		if _, err := os.Lstat(try); errors.Is(err, os.ErrNotExist) {
			return try
		}
		try = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), i, ext)
	}
}

const msgUsage = "usage: fetch [-raw] [-o file] <url>\n" +
	"A page comes as Markdown of its main text; JSON, text and XML as they are; any other file is saved here."

func msgBadURL(s string) string { return fmt.Sprintf("fetch: %q is not an http or https URL", s) }

func msgStatus(status string) string { return "fetch: the server answered " + status }

func msgSaved(n int, media, file string) string {
	if media == "" {
		media = "unknown type"
	}
	return fmt.Sprintf("saved %d bytes (%s) to %s", n, media, file)
}

func msgCut(n int) string { return fmt.Sprintf("fetch: only the first %dMB were read", n>>20) }
