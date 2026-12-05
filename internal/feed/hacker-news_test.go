package feed_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/feed"
)

const (
	hackerNewsFeedPath = "/rss"
	hackerNewsRSS      = "hacker-news/rss.xml"
	databasesStory     = domain.URL("https://blog.example.com/posts/databases")
	compilersStory     = domain.URL("https://example.org/2026/12/compilers")
)

func itemURLs(items []feed.Item) []domain.URL {
	urls := make([]domain.URL, 0, len(items))
	for _, item := range items {
		urls = append(urls, item.URL)
	}
	return urls
}

func TestFetchHackerNewsFeedGivesEachStoryItsOriginalArticleURL(t *testing.T) {
	srv := serveFixtures(t, map[string]string{hackerNewsFeedPath: hackerNewsRSS})

	items, err := feed.NewClient(timeout, feed.WithLoopbackAllowed()).Fetch(context.Background(), mustURL(t, srv.URL+hackerNewsFeedPath))

	require.NoError(t, err)
	require.Equal(t, []feed.Item{
		{URL: databasesStory, Title: "A story about databases", Excerpt: "Comments", PublishedAt: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)},
		{URL: compilersStory, Title: "A story about compilers", Excerpt: "Comments", PublishedAt: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)},
	}, items)
}

func TestFetchSkipsAHackerNewsThreadItemAndKeepsTheOtherItemsInOrder(t *testing.T) {
	srv := serveFixtures(t, map[string]string{hackerNewsFeedPath: hackerNewsRSS})

	items, err := feed.NewClient(timeout, feed.WithLoopbackAllowed()).Fetch(context.Background(), mustURL(t, srv.URL+hackerNewsFeedPath))

	require.NoError(t, err)
	require.Equal(t, []domain.URL{databasesStory, compilersStory}, itemURLs(items))
}

func TestFetchSkipsEverySpellingOfAHackerNewsThread(t *testing.T) {
	srv := serveFixtures(t, map[string]string{hackerNewsFeedPath: "hacker-news/threads.xml"})

	items, err := feed.NewClient(timeout, feed.WithLoopbackAllowed()).Fetch(context.Background(), mustURL(t, srv.URL+hackerNewsFeedPath))

	require.NoError(t, err)
	require.Equal(t, []domain.URL{"https://blog.example.com/posts/the-one"}, itemURLs(items))
}

func TestFetchOfAFeedOfOnlyHackerNewsThreadsGivesNoItemAndNoError(t *testing.T) {
	const threadsOnly = `<?xml version="1.0"?><rss version="2.0"><channel><title>Hacker News</title>
<item><title>Ask HN: One</title><link>https://news.ycombinator.com/item?id=46100021</link></item>
<item><title>Ask HN: Two</title><link>https://news.ycombinator.com/item?id=46100022</link></item>
</channel></rss>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(threadsOnly))
	}))
	t.Cleanup(srv.Close)

	items, err := feed.NewClient(timeout, feed.WithLoopbackAllowed()).Fetch(context.Background(), mustURL(t, srv.URL+hackerNewsFeedPath))

	require.NoError(t, err)
	require.NotNil(t, items)
	require.Empty(t, itemURLs(items))
}

func TestFetchPagedSkipsHackerNewsThreadItems(t *testing.T) {
	const page = 2
	body, err := os.ReadFile(filepath.Join("testdata", hackerNewsRSS))
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != hackerNewsFeedPath || r.URL.Query().Get("paged") != strconv.Itoa(page) {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	items, err := feed.NewClient(timeout, feed.WithLoopbackAllowed()).FetchPaged(context.Background(), mustURL(t, srv.URL+hackerNewsFeedPath), page)

	require.NoError(t, err)
	require.Equal(t, []domain.URL{databasesStory, compilersStory}, itemURLs(items))
}

func TestFetchKeepsLookalikesOfAHackerNewsThreadInOtherFeeds(t *testing.T) {
	srv := serveFixtures(t, map[string]string{"/feed.xml": "hacker-news/lookalikes.xml"})

	items, err := feed.NewClient(timeout, feed.WithLoopbackAllowed()).Fetch(context.Background(), mustURL(t, srv.URL+"/feed.xml"))

	require.NoError(t, err)
	require.Equal(t, []domain.URL{
		"https://example.com/item?id=5",
		"https://news.ycombinator.com/newest",
		"https://www.ycombinator.com/blog/x",
	}, itemURLs(items))
}
