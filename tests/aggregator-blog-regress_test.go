package tests_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	controllerslack "github.com/sadensmol/blogger/internal/controller/slack"
	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/feed"
	"github.com/sadensmol/blogger/internal/llm"
	"github.com/sadensmol/blogger/internal/repository"
	"github.com/sadensmol/blogger/internal/service"
	"github.com/sadensmol/blogger/internal/slackpost"
	"github.com/sadensmol/blogger/internal/usecase"
	"github.com/sadensmol/blogger/tests"
	testsrepository "github.com/sadensmol/blogger/tests/repository"
)

const (
	regressArticlePath  = "/posts/refused"
	regressCommonFeed   = "/feed.xml"
	regressRootFeed     = "/site/rss"
	regressBlogPath     = "/writing"
	regressBlogTitle    = "Regress Blog"
	regressRootTitle    = "Regress Root"
	regressFeedFmt      = `<?xml version="1.0"?><rss version="2.0"><channel><title>%s</title><link>%s</link><item><title>One</title><link>%s/one</link></item></channel></rss>`
	regressRootFeedPage = `<html><head><title>Regress Root</title><link rel="alternate" type="application/rss+xml" href="/site/rss"></head><body></body></html>`
	regressRootPageFmt  = `<html><head><title>%s</title></head><body>%s</body></html>`
)

func TestSameBlogAsIsFalseForLinksOfTwoBlogs(t *testing.T) {
	cases := []struct {
		name, article, blogPage string
	}{
		{"another host", "https://blog.example.com/posts/a", "https://news.ycombinator.com/"},
		{"a subdomain of the blog host", "https://blog.example.com/posts/a", "https://example.com/"},
		{"medium under another first path part", "https://medium.com/@alice/a-post-1a2b3c", "https://medium.com/some-publication"},
		{"a medium subdomain and a medium author", "https://alice.medium.com/a-post-1a2b3c", "https://medium.com/@alice"},
		{"a medium author and the medium root", "https://medium.com/@alice/a-post-1a2b3c", "https://medium.com/"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			article, err := domain.ParseURL(tt.article)
			require.NoError(t, err)
			blogPage, err := domain.ParseURL(tt.blogPage)
			require.NoError(t, err)

			require.False(t, article.SameBlogAs(blogPage))
			require.False(t, blogPage.SameBlogAs(article))
		})
	}
}

func TestPlatformBlogPageIsNoneOffTheMediumBlogPaths(t *testing.T) {
	for _, raw := range []string{
		"https://blog.example.com/posts/a",
		"https://alice.medium.com/a-post-1a2b3c",
		"https://medium.com/",
	} {
		t.Run(raw, func(t *testing.T) {
			u, err := domain.ParseURL(raw)
			require.NoError(t, err)

			page, ok := u.PlatformBlogPage()

			require.False(t, ok)
			require.Empty(t, page)
		})
	}
}

type AggregatorBlogRegressTestSuite struct {
	tests.Suite

	feeds     *tests.FakeFeeds
	slack     *tests.FakeSlack
	sources   *testsrepository.Source
	svc       *service.Source
	handler   *controllerslack.Handler
	articleID int64
}

func TestAggregatorBlogRegressTestSuite(t *testing.T) {
	suite.Run(t, &AggregatorBlogRegressTestSuite{})
}

func (s *AggregatorBlogRegressTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.slack = tests.NewFakeSlack()
	s.sources = testsrepository.NewSource(s.DB)
	s.svc = service.NewSource(repository.NewSource(s.DB), feed.NewClient(5*time.Second, feed.WithLoopbackAllowed()), s.Clock.Now)

	app := tests.NewApp(s.T(), tests.AppData{
		DB:          s.DB,
		Now:         s.Clock.Now,
		Agents:      tests.NewFakeAgents(s.T()),
		Backends:    []llm.Backend{llm.Claude},
		SlackURL:    s.slack.URL,
		ChannelID:   digestChannelID,
		ProfilePath: writeLearnedProfile(s.T()),
		Location:    time.UTC,
		DigestSize:  digestSize,
	})
	s.handler = controllerslack.NewHandler(controllerslack.HandlerData{
		Jobs:       usecase.NewJobs(app.JobsData(3)),
		Suggest:    app.Suggest,
		Sources:    app.Sources,
		Articles:   app.Articles,
		Votes:      app.Votes,
		Poster:     app.Poster,
		ChannelID:  digestChannelID,
		OwnerID:    tests.OwnerID,
		Background: s.Ctx,
	})

	sourceID, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		SiteURL: "https://news.ycombinator.com/",
		FeedURL: "https://news.ycombinator.com/rss",
		Title:   "Hacker News",
		Status:  string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)
	s.articleID, err = testsrepository.NewArticle(s.DB).Insert(s.Ctx, testsrepository.ArticleRow{
		SourceID: sourceID, URL: s.feeds.URL() + regressArticlePath, PublishedAt: s.Clock.Now(), Now: s.Clock.Now(),
	})
	s.Require().NoError(err)
}

func (s *AggregatorBlogRegressTestSuite) TearDownTest() {
	s.handler.Wait()
	s.feeds.Close()
	s.slack.Close()
	s.Suite.TearDownTest()
}

// ownerClick clicks the add-blog button of the article; the fake server never serves the article page, so it answers 404.
func (s *AggregatorBlogRegressTestSuite) ownerClick() {
	payload := fmt.Sprintf(`{"type":"block_actions","user":{"id":%q},"channel":{"id":%q},"response_url":%q,`+
		`"actions":[{"type":"button","block_id":"b1","action_id":%q,"value":%q}]}`,
		tests.OwnerID, digestChannelID, fmt.Sprintf("%s/response/click", s.slack.URL),
		slackpost.AddArticleBlogAction, strconv.FormatInt(s.articleID, 10))
	var cb slack.InteractionCallback
	s.Require().NoError(json.Unmarshal([]byte(payload), &cb))

	s.handler.BlockActions(s.Ctx, cb)
	s.handler.Wait()
}

func (s *AggregatorBlogRegressTestSuite) replyTexts() []string {
	var texts []string
	for _, raw := range s.slack.Replies() {
		msg := parseSlackMessage(s.T(), raw)
		s.Empty(msg.Blocks, "a click reply has no token line")
		texts = append(texts, msg.Text)
	}
	return texts
}

func (s *AggregatorBlogRegressTestSuite) serveCommonFeed() {
	blogPage := s.feeds.URL() + regressBlogPath
	s.feeds.Set(regressCommonFeed, rssType, fmt.Sprintf(regressFeedFmt, regressBlogTitle, blogPage, blogPage))
}

func (s *AggregatorBlogRegressTestSuite) TestAggregatorClickOnAnUnreadableArticlePageAddsTheBlogOfTheCommonPathFeed() {
	s.serveCommonFeed()
	blogPage, feedURL := s.feeds.URL()+regressBlogPath, s.feeds.URL()+regressCommonFeed

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id, err := s.sources.IDBySiteURL(s.Ctx, blogPage)
	s.Require().NoError(err)
	urls, err := s.sources.URLs(s.Ctx, id)
	s.Require().NoError(err)
	s.Equal(feedURL, urls.FeedURL.String)
	detail, err := s.sources.Detail(s.Ctx, feedURL)
	s.Require().NoError(err)
	s.Equal(testsrepository.SourceDetail{Status: string(domain.SourceActive), Origin: string(domain.OriginUser)}, detail)
	s.Equal([]string{fmt.Sprintf("Added #%d %s (%s).", id, regressBlogTitle, blogPage)}, s.replyTexts())
}

func (s *AggregatorBlogRegressTestSuite) TestAggregatorClickOnAnUnreadableArticlePageAddsTheFeedNamedOnTheSiteRoot() {
	feedURL := s.feeds.URL() + regressRootFeed
	s.feeds.Set("/", htmlType, regressRootFeedPage)
	s.feeds.Set(regressRootFeed, rssType, fmt.Sprintf(regressFeedFmt, regressRootTitle, s.feeds.URL()+"/", s.feeds.URL()))

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id, err := s.sources.IDByFeedURL(s.Ctx, feedURL)
	s.Require().NoError(err)
	texts := s.replyTexts()
	s.Require().Len(texts, 1)
	s.True(strings.HasPrefix(texts[0], fmt.Sprintf("Added #%d %s (", id, regressRootTitle)), texts[0])
}

func (s *AggregatorBlogRegressTestSuite) TestAggregatorClickOnAnUnreadableArticlePageOfAListedFeedRepliesAlreadyInTheList() {
	s.serveCommonFeed()
	_, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		FeedURL: s.feeds.URL() + regressCommonFeed, Title: regressBlogTitle, Status: string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	s.Equal([]string{clickAlreadyListed}, s.replyTexts())
}

func (s *AggregatorBlogRegressTestSuite) TestBlogsAddOfASiteRootThatLinksThreePostsOfAFolderStillFindsNoArticles() {
	var links strings.Builder
	for i := range 3 {
		fmt.Fprintf(&links, `<a href="/posts/post-%d">Post %d</a>`, i, i)
	}
	s.feeds.Set("/", htmlType, fmt.Sprintf(regressRootPageFmt, regressRootTitle, links.String()))

	_, err := s.svc.Add(s.Ctx, s.feeds.URL()+"/")

	s.ErrorIs(err, domain.ErrNotFound)
	s.Equal(1, s.CountRows("source"))
}
