package feed_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/feed"
)

const rootPageHTML = `<html><head><title>Root</title></head><body>
<a href="/my-first-post">First</a><a href="/my-second-post">Second</a><a href="/my-third-post">Third</a>
<a href="/legal/privacy">Privacy</a><a href="/legal/terms">Terms</a><a href="/legal/cookies">Cookies</a>
<a href="/docs/a">A</a><a href="/docs/b">B</a>
</body></html>`

func serveRootPage(t *testing.T) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, rootPageHTML)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func linkURLs(links []domain.PageLink) []domain.URL {
	urls := make([]domain.URL, 0, len(links))
	for _, link := range links {
		urls = append(urls, link.URL)
	}
	return urls
}

func TestScanPageOfASiteRootTakesNoFolderLinksAsArticles(t *testing.T) {
	srv := serveRootPage(t)
	client := feed.NewClient(timeout, feed.WithLoopbackAllowed())

	scan, err := client.ScanPage(t.Context(), mustURL(t, srv.URL+"/"), false)

	require.NoError(t, err)
	require.Empty(t, scan.Articles)
	require.Len(t, scan.Unclear, 8)
}

func TestFolderArticlesTakesOnlyTheLinksOfAFolderNamedThreeTimes(t *testing.T) {
	srv := serveRootPage(t)
	client := feed.NewClient(timeout, feed.WithLoopbackAllowed())
	scan, err := client.ScanPage(t.Context(), mustURL(t, srv.URL+"/"), false)
	require.NoError(t, err)

	articles := feed.FolderArticles(scan.Unclear)

	require.Equal(t, []domain.URL{
		mustURL(t, srv.URL+"/legal/privacy"), mustURL(t, srv.URL+"/legal/terms"), mustURL(t, srv.URL+"/legal/cookies"),
	}, linkURLs(articles))
}
