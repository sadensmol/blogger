package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sadensmol/blogger/internal/domain"
)

func parseURL(t *testing.T, raw string) domain.URL {
	t.Helper()

	u, err := domain.ParseURL(raw)
	require.NoError(t, err)
	return u
}

func TestSameBlogAsIsTrueForTwoLinksOnOneHost(t *testing.T) {
	const (
		article  = "https://blog.example.com/posts/databases"
		blogPage = "https://blog.example.com/"
	)

	require.True(t, parseURL(t, article).SameBlogAs(parseURL(t, blogPage)))
}

func TestSameBlogAsIgnoresTheWWWPrefix(t *testing.T) {
	const (
		withWWW    = "https://www.example.com/posts/a"
		withoutWWW = "https://example.com/"
	)

	require.True(t, parseURL(t, withWWW).SameBlogAs(parseURL(t, withoutWWW)))
	require.True(t, parseURL(t, withoutWWW).SameBlogAs(parseURL(t, withWWW)))
}

func TestSameBlogAsIgnoresThePort(t *testing.T) {
	const (
		article  = "http://127.0.0.1:8080/posts/a"
		blogPage = "http://127.0.0.1:9090/"
	)

	require.True(t, parseURL(t, article).SameBlogAs(parseURL(t, blogPage)))
}

func TestSameBlogAsOnMediumIsTrueUnderTheSameFirstPathPart(t *testing.T) {
	tests := []struct {
		name, article, blogPage string
	}{
		{"an author page", "https://medium.com/@alice/a-post-1a2b3c", "https://medium.com/@alice"},
		{"a publication page", "https://medium.com/some-publication/a-post-4d5e6f", "https://medium.com/some-publication"},
		{"two articles of one author", "https://medium.com/@alice/a-post-1a2b3c", "https://medium.com/@alice/another-post-7a8b9c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.True(t, parseURL(t, tt.article).SameBlogAs(parseURL(t, tt.blogPage)))
		})
	}
}

func TestSameBlogAsTakesAMediumSubdomainAsASiteOfItsOwn(t *testing.T) {
	const (
		article  = "https://alice.medium.com/a-post-1a2b3c"
		blogPage = "https://alice.medium.com/"
	)

	require.True(t, parseURL(t, article).SameBlogAs(parseURL(t, blogPage)))
}

func TestPlatformBlogPageOfAMediumArticleIsItsFirstPathPart(t *testing.T) {
	tests := []struct {
		name, article string
		want          domain.URL
	}{
		{"an author", "https://medium.com/@alice/a-post-1a2b3c", "https://medium.com/@alice"},
		{"a publication", "https://medium.com/some-publication/a-post-4d5e6f", "https://medium.com/some-publication"},
		{"an author page itself", "https://medium.com/@alice", "https://medium.com/@alice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, ok := parseURL(t, tt.article).PlatformBlogPage()

			require.True(t, ok)
			require.Equal(t, tt.want, page)
		})
	}
}

func TestPlatformBlogPageOfAMediumArticleDropsTheQuery(t *testing.T) {
	const (
		article = "https://medium.com/@alice/a-post-1a2b3c?source=rss----1a2b3c---4"
		want    = domain.URL("https://medium.com/@alice")
	)

	page, ok := parseURL(t, article).PlatformBlogPage()

	require.True(t, ok)
	require.Equal(t, want, page)
}

func TestPlatformBlogPageOfAnHTTPMediumArticleIsHTTPS(t *testing.T) {
	const (
		article = "http://medium.com/@alice/a-post-1a2b3c"
		want    = domain.URL("https://medium.com/@alice")
	)

	page, ok := parseURL(t, article).PlatformBlogPage()

	require.True(t, ok)
	require.Equal(t, want, page)
}
