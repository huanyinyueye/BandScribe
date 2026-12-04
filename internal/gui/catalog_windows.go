package gui

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

const catalogHost = "www.mutopiaproject.org"
const catalogBase = "https://" + catalogHost

var catalogHTTP = &http.Client{
	Timeout: 25 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type catalogScore struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Composer   string `json:"composer"`
	Instrument string `json:"instrument"`
	License    string `json:"license"`
}

func searchScoreCatalog(r *http.Request) (any, error) {
	var query struct{ Query string }
	if err := decode(r, &query); err != nil {
		return nil, err
	}
	query.Query = strings.TrimSpace(query.Query)
	if query.Query == "" || utf8.RuneCountInString(query.Query) > 120 {
		return nil, apiError(http.StatusBadRequest, "api.catalogQueryLength")
	}
	params := url.Values{"searchingfor": {mutopiaSearchTerm(query.Query)}}
	document, err := catalogDocument(r.Context(), "/cgibin/make-table.cgi?"+params.Encode())
	if err != nil {
		return nil, err
	}
	scores := make([]catalogScore, 0, 12)
	for node := range document.Descendants() {
		if node.Type != html.ElementNode || node.Data != "table" ||
			!strings.Contains(" "+nodeAttribute(node, "class")+" ", " result-table ") {
			continue
		}
		var rows [][]string
		var id int
		for entry := range node.Descendants() {
			if entry.Type != html.ElementNode {
				continue
			}
			switch entry.Data {
			case "tr":
				var cells []string
				for cell := range entry.ChildNodes() {
					if cell.Type == html.ElementNode && cell.Data == "td" {
						cells = append(cells, catalogText(cell))
					}
				}
				rows = append(rows, cells)
			case "a":
				if value, ok := strings.CutPrefix(nodeAttribute(entry, "href"), "piece-info.cgi?id="); ok {
					id, _ = strconv.Atoi(value)
				}
			}
		}
		if id > 0 && len(rows) >= 3 && len(rows[0]) >= 2 && len(rows[1]) >= 1 && len(rows[2]) >= 2 &&
			rows[0][0] != "" && rows[2][1] != "" {
			scores = append(scores, catalogScore{id, rows[0][0], rows[0][1], rows[1][0], rows[2][1]})
		}
		if len(scores) == 12 {
			break
		}
	}
	return scores, nil
}

func mutopiaSearchTerm(query string) string {
	plain := strings.Map(func(letter rune) rune {
		if unicode.Is(unicode.Mn, letter) {
			return -1
		}
		return letter
	}, norm.NFD.String(query))
	if plain != "" && strings.IndexFunc(plain, func(letter rune) bool { return letter > unicode.MaxASCII }) < 0 {
		return plain
	}
	return query
}

func downloadCatalogPDF(w http.ResponseWriter, r *http.Request) {
	var selection struct{ ID int }
	if err := decode(r, &selection); err != nil {
		writeError(w, err)
		return
	}
	if selection.ID <= 0 {
		writeError(w, apiError(http.StatusBadRequest, "api.catalogPickResult"))
		return
	}
	document, err := catalogDocument(r.Context(), "/cgibin/piece-info.cgi?id="+strconv.Itoa(selection.ID))
	if err != nil {
		writeError(w, err)
		return
	}
	pdf := catalogPDFURL(document)
	if pdf == nil {
		writeError(w, apiError(http.StatusNotFound, "api.catalogNoPdf"))
		return
	}
	data, err := fetchCatalog(r.Context(), pdf.String(), maxPDFBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		writeError(w, apiError(http.StatusBadGateway, "api.catalogBadPdf"))
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(pdf.Path)}))
	_, _ = w.Write(data)
}

func catalogPDFURL(document *html.Node) *url.URL {
	for node := range document.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" {
			continue
		}
		href, err := url.Parse(nodeAttribute(node, "href"))
		if err == nil && href.Scheme == "https" && href.Host == catalogHost && href.User == nil &&
			strings.HasPrefix(href.Path, "/ftp/") && path.Clean(href.Path) == href.Path &&
			strings.HasSuffix(href.Path, "-a4.pdf") && href.RawQuery == "" && !href.ForceQuery && href.Fragment == "" {
			return href
		}
	}
	return nil
}

func catalogDocument(ctx context.Context, relative string) (*html.Node, error) {
	data, err := fetchCatalog(ctx, catalogBase+relative, 2<<20)
	if err != nil {
		return nil, err
	}
	return html.Parse(bytes.NewReader(data))
}

func fetchCatalog(ctx context.Context, address string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	response, err := catalogHTTP.Do(request)
	if err != nil {
		return nil, apiError(http.StatusBadGateway, "api.catalogOffline")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, apiError(http.StatusBadGateway, "api.catalogUnavailable")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, apiError(http.StatusBadGateway, "api.catalogIncomplete")
	}
	return data, nil
}

func catalogText(node *html.Node) string {
	var result strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			result.WriteString(child.Data)
		}
	}
	return strings.Join(strings.Fields(result.String()), " ")
}

func nodeAttribute(node *html.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Namespace == "" && attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}
