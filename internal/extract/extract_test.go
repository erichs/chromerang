package extract

import (
	"strings"
	"testing"
)

const sampleHTML = `<!DOCTYPE html>
<html>
<head><title>Test Article</title></head>
<body>
<nav>Navigation here</nav>
<article>
<h1>Main Title</h1>
<p>This is the main article content that should be extracted.</p>
<p>More content here with important information.</p>
</article>
<aside>Sidebar ads</aside>
<script>alert('bad')</script>
</body>
</html>`

const minimalArticleHTML = `<!DOCTYPE html>
<html>
<head><title>Simple Article</title></head>
<body>
<article>
<h1>Article Heading</h1>
<p>This is paragraph one with enough content to be recognized as an article by readability algorithms.</p>
<p>This is paragraph two continuing the article content with additional meaningful text.</p>
<p>This is paragraph three providing more substance to ensure extraction works correctly.</p>
</article>
</body>
</html>`

const htmlWithScripts = `<div>
<p>Safe content here.</p>
<script>alert('malicious');</script>
<p>More safe content.</p>
</div>`

const htmlWithTags = `<div class="wrapper">
<h1>Heading</h1>
<p>Paragraph with <strong>bold</strong> and <em>italic</em> text.</p>
<a href="http://example.com">Link text</a>
</div>`

func TestExtractArticle(t *testing.T) {
	tests := []struct {
		name           string
		html           string
		url            string
		wantErr        bool
		wantContentHas []string
	}{
		{
			name:           "extracts article content",
			html:           minimalArticleHTML,
			url:            "http://example.com/article",
			wantContentHas: []string{"paragraph one", "paragraph two"},
		},
		{
			name:    "handles empty HTML",
			html:    "",
			url:     "http://example.com/empty",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			article, err := ExtractArticle(tt.html, tt.url)

			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if article == nil {
				t.Fatal("expected article, got nil")
			}

			for _, want := range tt.wantContentHas {
				if !strings.Contains(strings.ToLower(article.Content), strings.ToLower(want)) {
					t.Errorf("content should contain %q", want)
				}
			}
		})
	}
}

func TestSanitize(t *testing.T) {
	tests := []struct {
		name     string
		html     string
		wantHas  []string
		wantLack []string
	}{
		{
			name:     "removes all HTML tags",
			html:     htmlWithTags,
			wantHas:  []string{"Heading", "Paragraph", "bold", "italic"},
			wantLack: []string{"<div>", "</div>", "<h1>", "<p>", "<strong>"},
		},
		{
			name:     "removes script tags",
			html:     htmlWithScripts,
			wantHas:  []string{"Safe content"},
			wantLack: []string{"<script>", "alert", "malicious"},
		},
		{
			name:    "handles empty input",
			html:    "",
			wantHas: []string{},
		},
		{
			name:    "handles plain text",
			html:    "Just plain text without any HTML",
			wantHas: []string{"Just plain text"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Sanitize(tt.html)

			for _, want := range tt.wantHas {
				if !strings.Contains(result, want) {
					t.Errorf("result should contain %q, got: %s", want, result)
				}
			}

			for _, notWant := range tt.wantLack {
				if strings.Contains(result, notWant) {
					t.Errorf("result should not contain %q", notWant)
				}
			}
		})
	}
}

func TestSanitizeRemovesAllTags(t *testing.T) {
	html := `<html><head><title>Test</title></head><body><div class="test"><p>Content</p></div></body></html>`
	result := Sanitize(html)

	if strings.Contains(result, "<") || strings.Contains(result, ">") {
		t.Errorf("result should not contain angle brackets, got: %s", result)
	}
}

func TestExtract(t *testing.T) {
	t.Run("end-to-end extraction", func(t *testing.T) {
		title, body, err := Extract(minimalArticleHTML, "http://example.com/article")

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if title == "" {
			t.Error("title should not be empty")
		}

		if body == "" {
			t.Error("body should not be empty")
		}

		// Body should be plain text
		if strings.Contains(body, "<") || strings.Contains(body, ">") {
			t.Error("body should be plain text without HTML tags")
		}
	})

	t.Run("returns empty for empty HTML", func(t *testing.T) {
		title, body, err := Extract("", "http://example.com/empty")

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if title != "" || body != "" {
			t.Error("expected empty strings for empty HTML")
		}
	})
}

func TestExtractHandlesMalformedHTML(t *testing.T) {
	malformedHTML := `<html><head><title>Broken<body><p>Unclosed paragraph<script>alert('bad'`

	// Should not panic
	_, _, err := Extract(malformedHTML, "http://example.com/broken")
	if err != nil {
		t.Fatalf("unexpected error for malformed HTML: %v", err)
	}
}

func TestArticleStruct(t *testing.T) {
	article := &Article{
		Title:   "Test Title",
		Content: "Test Content",
	}

	if article.Title != "Test Title" {
		t.Errorf("Title = %q, want %q", article.Title, "Test Title")
	}

	if article.Content != "Test Content" {
		t.Errorf("Content = %q, want %q", article.Content, "Test Content")
	}
}

func BenchmarkSanitize(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Sanitize(htmlWithTags)
	}
}
