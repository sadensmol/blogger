package tests_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/feed"
	"github.com/sadensmol/blogger/internal/repository"
	"github.com/sadensmol/blogger/internal/service"
	"github.com/sadensmol/blogger/tests"
	testsrepository "github.com/sadensmol/blogger/tests/repository"
)

const (
	hackerNewsFeedPath   = "/rss"
	hackerNewsHome       = domain.URL("https://news.ycombinator.com/")
	hackerNewsItemFmt    = `<item><title>%s</title><link>%s</link><pubDate>%s</pubDate><comments>%s</comments><description><![CDATA[<a href="%s">Comments</a>]]></description></item>`
	hackerNewsChannelFmt = `<?xml version="1.0"?><rss version="2.0"><channel><title>Hacker News</title><link>https://news.ycombinator.com/</link><description>Links for the intellectual and/or curious.</description>%s</channel></rss>`
)

type hackerNewsStory struct {
	title, link, comments string
	published             time.Time
}

type HackerNewsFetchTestSuite struct {
	tests.Suite

	feeds       *tests.FakeFeeds
	sources     *testsrepository.Source
	articleRows *testsrepository.Article
	runs        *testsrepository.Run
	articles    *service.Articles
}

func TestHackerNewsFetchTestSuite(t *testing.T) {
	suite.Run(t, &HackerNewsFetchTestSuite{})
}

func (s *HackerNewsFetchTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.sources = testsrepository.NewSource(s.DB)
	s.articleRows = testsrepository.NewArticle(s.DB)
	s.runs = testsrepository.NewRun(s.DB)
	s.articles = service.NewArticles(service.ArticlesData{
		Sources:  service.NewSource(repository.NewSource(s.DB), nil, s.Clock.Now),
		Repo:     repository.NewArticle(s.DB),
		Verdicts: repository.NewLinkVerdict(s.DB),
		Feeds:    feed.NewClient(5*time.Second, feed.WithLoopbackAllowed()),
		Runs:     service.NewRuns(repository.NewRun(s.DB), s.Clock.Now),
		History:  tests.HistoryWindow,
		Now:      s.Clock.Now,
	})
}

func (s *HackerNewsFetchTestSuite) TearDownTest() {
	s.feeds.Close()
	s.Suite.TearDownTest()
}

func (s *HackerNewsFetchTestSuite) setHackerNewsFeed(path string, stories ...hackerNewsStory) {
	var items string
	for _, story := range stories {
		items += fmt.Sprintf(hackerNewsItemFmt, story.title, story.link, story.published.Format(time.RFC1123Z), story.comments, story.comments)
	}
	s.feeds.Set(path, rssType, fmt.Sprintf(hackerNewsChannelFmt, items))
}

func (s *HackerNewsFetchTestSuite) insertHackerNewsSource() int64 {
	id, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		FeedURL: s.feeds.URL() + hackerNewsFeedPath,
		Title:   "Hacker News",
		Status:  string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)
	return id
}

func (s *HackerNewsFetchTestSuite) storedURLs(sourceID int64) []string {
	articles, err := s.articleRows.ListBySource(s.Ctx, sourceID)
	s.Require().NoError(err)
	var urls []string
	for _, a := range articles {
		urls = append(urls, a.URL)
	}
	return urls
}

func (s *HackerNewsFetchTestSuite) storedOnHackerNews(urls []string) []string {
	var onHackerNews []string
	for _, raw := range urls {
		if domain.URL(raw).SameSiteAs(hackerNewsHome) {
			onHackerNews = append(onHackerNews, raw)
		}
	}
	return onHackerNews
}

func (s *HackerNewsFetchTestSuite) TestFetchAllStoresOnlyTheOriginalArticlesOfAHackerNewsFeed() {
	const (
		databases = "https://blog.example.com/posts/databases"
		compilers = "https://example.org/2026/12/compilers"
		askThread = "https://news.ycombinator.com/item?id=46100002"
		showPost  = "http://news.ycombinator.com/item?id=46100004"
	)
	published := s.Clock.Now().Add(-time.Hour)
	s.setHackerNewsFeed(hackerNewsFeedPath,
		hackerNewsStory{title: "A story about databases", link: databases, comments: "https://news.ycombinator.com/item?id=46100001", published: published},
		hackerNewsStory{title: "Ask HN: How do you read papers?", link: askThread, comments: askThread, published: published},
		hackerNewsStory{title: "A story about compilers", link: compilers, comments: "https://news.ycombinator.com/item?id=46100003", published: published},
		hackerNewsStory{title: "Show HN: A text-only post", link: showPost, comments: showPost, published: published},
	)
	id := s.insertHackerNewsSource()

	n, err := s.articles.FetchAll(s.Ctx)

	s.Require().NoError(err)
	s.Equal(2, n)
	urls := s.storedURLs(id)
	s.ElementsMatch([]string{databases, compilers}, urls)
	s.Empty(s.storedOnHackerNews(urls))
}

func (s *HackerNewsFetchTestSuite) TestFetchAllOfAHackerNewsFeedOfOnlyThreadsStoresNothingAndDoesNotFailTheBlog() {
	const (
		askThread  = "https://news.ycombinator.com/item?id=46100011"
		tellThread = "https://news.ycombinator.com/item?id=46100012"
	)
	published := s.Clock.Now().Add(-time.Hour)
	s.setHackerNewsFeed(hackerNewsFeedPath,
		hackerNewsStory{title: "Ask HN: What are you working on?", link: askThread, comments: askThread, published: published},
		hackerNewsStory{title: "Tell HN: A text-only post", link: tellThread, comments: tellThread, published: published},
	)
	s.insertHackerNewsSource()

	n, err := s.articles.FetchAll(s.Ctx)

	s.Require().NoError(err)
	s.Equal(0, n)
	s.Equal(0, s.CountRows("article"))
	status, err := s.runs.Status(s.Ctx, firstRunID)
	s.Require().NoError(err)
	s.Equal(string(domain.RunStatusOK), status)
	_, err = s.articles.FetchAll(s.Ctx)
	s.Require().NoError(err)
	s.Equal(2, s.feeds.Requests(hackerNewsFeedPath), "a feed of only threads is read, not a failed feed that waits")
}

func (s *HackerNewsFetchTestSuite) TestBackfillOfAHackerNewsFeedStoresOnlyTheOriginalArticlesOfItsOlderPages() {
	const (
		recent      = "https://blog.example.com/posts/recent"
		older       = "https://example.org/2026/10/older"
		olderThread = "https://news.ycombinator.com/item?id=45000002"
	)
	s.setHackerNewsFeed(hackerNewsFeedPath,
		hackerNewsStory{title: "A recent story", link: recent, comments: "https://news.ycombinator.com/item?id=46100001", published: s.Clock.Now().Add(-time.Hour)},
	)
	s.setHackerNewsFeed(hackerNewsFeedPath+"?paged=2",
		hackerNewsStory{title: "Ask HN: An older question", link: olderThread, comments: olderThread, published: s.Clock.Now().Add(-30 * 24 * time.Hour)},
		hackerNewsStory{title: "An older story", link: older, comments: "https://news.ycombinator.com/item?id=45000003", published: s.Clock.Now().Add(-31 * 24 * time.Hour)},
	)
	id, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		SiteURL: s.feeds.URL(),
		FeedURL: s.feeds.URL() + hackerNewsFeedPath,
		Title:   "Hacker News",
		Status:  string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)

	_, err = s.articles.FetchAll(s.Ctx)
	s.Require().NoError(err)
	_, err = s.articles.Backfill(s.Ctx)
	s.Require().NoError(err)

	s.Equal(1, s.feeds.Requests(hackerNewsFeedPath+"?paged=2"))
	urls := s.storedURLs(id)
	s.ElementsMatch([]string{recent, older}, urls)
	s.Empty(s.storedOnHackerNews(urls))
}
