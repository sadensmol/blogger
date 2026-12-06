package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sadensmol/blogger/internal/domain"
)

const hackerNewsThread = "https://news.ycombinator.com/item?id=46100002"

func parseURLs(t *testing.T, raws []string) []domain.URL {
	t.Helper()

	urls := make([]domain.URL, 0, len(raws))
	for _, raw := range raws {
		u, err := domain.ParseURL(raw)
		require.NoError(t, err)
		urls = append(urls, u)
	}
	return urls
}

func TestIsHackerNewsThreadIsTrueForADiscussionThread(t *testing.T) {
	thread, err := domain.ParseURL(hackerNewsThread)
	require.NoError(t, err)

	require.True(t, thread.IsHackerNewsThread())
}

func TestIsHackerNewsThreadIsTrueForEverySpellingOfAThread(t *testing.T) {
	spellings := parseURLs(t, []string{
		"http://news.ycombinator.com/item?id=46100002",
		"HTTPS://NEWS.YCOMBINATOR.COM/item?id=46100002",
		"https://news.ycombinator.com:443/item?id=46100002",
		"https://news.ycombinator.com/item/?id=46100002",
		"https://news.ycombinator.com/item?id=46100002#46100010",
		"https://news.ycombinator.com/item?id=46100002&utm_source=rss",
		"https://news.ycombinator.com/item?id=46100002&p=2",
	})

	var notThreads []domain.URL
	for _, u := range spellings {
		if !u.IsHackerNewsThread() {
			notThreads = append(notThreads, u)
		}
	}

	require.Empty(t, notThreads)
}

func TestIsHackerNewsThreadTellsAThreadFromLookalikes(t *testing.T) {
	urls := parseURLs(t, []string{
		hackerNewsThread,
		"https://news.ycombinator.com/",
		"https://news.ycombinator.com/newest",
		"https://news.ycombinator.com/from?site=example.com",
		"https://news.ycombinator.com/user?id=pg",
		"https://www.ycombinator.com/blog/x",
		"https://ycombinator.com/item?id=46100002",
		"https://example.com/item?id=5",
		"https://example.com/news.ycombinator.com/item?id=5",
	})

	got := make([]bool, 0, len(urls))
	for _, u := range urls {
		got = append(got, u.IsHackerNewsThread())
	}

	require.Equal(t, []bool{true, false, false, false, false, false, false, false, false}, got)
}
