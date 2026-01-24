package extract

import (
	"net/url"
	"strings"

	"github.com/go-shiori/go-readability"
	"github.com/microcosm-cc/bluemonday"
)

// Article represents extracted article content.
type Article struct {
	Title   string
	Content string
}

// ExtractArticle extracts the main article from HTML using go-readability.
func ExtractArticle(html string, pageURL string) (*Article, error) {
	if html == "" {
		return nil, &EmptyHTMLError{}
	}

	parsedURL, err := url.Parse(pageURL)
	if err != nil {
		parsedURL = &url.URL{Scheme: "http", Host: "unknown"}
	}

	article, err := readability.FromReader(strings.NewReader(html), parsedURL)
	if err != nil {
		return nil, err
	}

	return &Article{
		Title:   article.Title,
		Content: article.Content,
	}, nil
}

// Sanitize removes all HTML tags and returns plain text.
func Sanitize(html string) string {
	// Use StrictPolicy which removes all HTML tags
	p := bluemonday.StrictPolicy()
	text := p.Sanitize(html)

	// Clean up whitespace
	text = strings.TrimSpace(text)

	// Normalize multiple spaces/newlines
	lines := strings.Split(text, "\n")
	var cleaned []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}

	return strings.Join(cleaned, "\n")
}

// Extract performs full content extraction: readability + sanitization.
// Returns empty strings (not error) if extraction fails.
func Extract(html string, pageURL string) (title, body string, err error) {
	if html == "" {
		return "", "", nil
	}

	article, err := ExtractArticle(html, pageURL)
	if err != nil {
		// Extraction failed, return empty
		return "", "", nil
	}

	if article == nil || article.Content == "" {
		return "", "", nil
	}

	title = article.Title
	body = Sanitize(article.Content)

	return title, body, nil
}

// EmptyHTMLError is returned when the input HTML is empty.
type EmptyHTMLError struct{}

func (e *EmptyHTMLError) Error() string {
	return "empty HTML input"
}
