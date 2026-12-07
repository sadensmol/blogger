package tests_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	controllerslack "github.com/sadensmol/blogger/internal/controller/slack"
	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/llm"
	"github.com/sadensmol/blogger/internal/slackpost"
	"github.com/sadensmol/blogger/internal/usecase"
	"github.com/sadensmol/blogger/tests"
	testsrepository "github.com/sadensmol/blogger/tests/repository"
)

const (
	clickHackerNewsPage = "https://news.ycombinator.com/"
	clickHackerNewsFeed = "https://news.ycombinator.com/rss"
	clickArticlePath    = "/posts/story"
	clickBlogPath       = "/blog"
	clickBlogFeedPath   = "/blog/feed.xml"
	clickBlogTitle      = "Example"
	clickRootTitle      = "Root Blog"
	clickOtherChannel   = "C2"
	clickUnknownArticle = "999"
	clickAlreadyListed  = "Already in the list."
	clickFailed         = "Something went wrong. See the logs."
	clickArticlePageFmt = `<html><head><title>Story</title>%s</head><body><p>A story.</p></body></html>`
	clickAlternateLink  = `<link rel="alternate" type="application/rss+xml" href="/blog/feed.xml">`
	clickFeedFmt        = `<?xml version="1.0"?><rss version="2.0"><channel><title>%s</title><link>%s</link><item><title>One</title><link>%s/one</link></item></channel></rss>`
	clickRootPageFmt    = `<html><head><title>%s</title></head><body>%s</body></html>`
)

type AggregatorBlogClickTestSuite struct {
	tests.Suite

	feeds     *tests.FakeFeeds
	slack     *tests.FakeSlack
	agents    *tests.FakeAgents
	sources   *testsrepository.Source
	articles  *testsrepository.Article
	handler   *controllerslack.Handler
	articleID int64
}

func TestAggregatorBlogClickTestSuite(t *testing.T) {
	suite.Run(t, &AggregatorBlogClickTestSuite{})
}

func (s *AggregatorBlogClickTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.slack = tests.NewFakeSlack()
	s.agents = tests.NewFakeAgents(s.T())
	s.sources = testsrepository.NewSource(s.DB)
	s.articles = testsrepository.NewArticle(s.DB)

	app := tests.NewApp(s.T(), tests.AppData{
		DB:          s.DB,
		Now:         s.Clock.Now,
		Agents:      s.agents,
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
		SiteURL: clickHackerNewsPage,
		FeedURL: clickHackerNewsFeed,
		Title:   "Hacker News",
		Status:  string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)
	s.articleID, err = s.articles.Insert(s.Ctx, testsrepository.ArticleRow{
		SourceID: sourceID, URL: s.articleURL(), PublishedAt: s.Clock.Now(), Now: s.Clock.Now(),
	})
	s.Require().NoError(err)
}

func (s *AggregatorBlogClickTestSuite) TearDownTest() {
	s.handler.Wait()
	s.feeds.Close()
	s.slack.Close()
	s.Suite.TearDownTest()
}

func (s *AggregatorBlogClickTestSuite) articleURL() string {
	return s.feeds.URL() + clickArticlePath
}

func (s *AggregatorBlogClickTestSuite) blogPage() string {
	return s.feeds.URL() + clickBlogPath
}

func (s *AggregatorBlogClickTestSuite) blogFeed() string {
	return s.feeds.URL() + clickBlogFeedPath
}

func (s *AggregatorBlogClickTestSuite) rootPage() string {
	return s.feeds.URL() + "/"
}

// serveArticleWithFeed serves the article page that names the feed of its blog.
func (s *AggregatorBlogClickTestSuite) serveArticleWithFeed() {
	s.feeds.Set(clickArticlePath, htmlType, fmt.Sprintf(clickArticlePageFmt, clickAlternateLink))
	s.feeds.Set(clickBlogFeedPath, rssType, fmt.Sprintf(clickFeedFmt, clickBlogTitle, s.blogPage(), s.blogPage()))
}

// serveArticleWithoutFeed serves the article page without a feed and a site root that lists articleCount articles.
func (s *AggregatorBlogClickTestSuite) serveArticleWithoutFeed(articleCount int) {
	s.feeds.Set(clickArticlePath, htmlType, fmt.Sprintf(clickArticlePageFmt, ""))
	var links strings.Builder
	for i := range articleCount {
		fmt.Fprintf(&links, `<a href="/posts/post-%d">Post %d</a>`, i, i)
	}
	s.feeds.Set("/", htmlType, fmt.Sprintf(clickRootPageFmt, clickRootTitle, links.String()))
}

func (s *AggregatorBlogClickTestSuite) clickWithValue(userID, channelID, value string) {
	payload := fmt.Sprintf(`{"type":"block_actions","user":{"id":%q},"channel":{"id":%q},"response_url":%q,`+
		`"actions":[{"type":"button","block_id":"b1","action_id":%q,"value":%q}]}`,
		userID, channelID, fmt.Sprintf("%s/response/click", s.slack.URL), slackpost.AddArticleBlogAction, value)
	var cb slack.InteractionCallback
	s.Require().NoError(json.Unmarshal([]byte(payload), &cb))

	s.handler.BlockActions(s.Ctx, cb)
	s.handler.Wait()
}

func (s *AggregatorBlogClickTestSuite) click(userID, channelID string) {
	s.clickWithValue(userID, channelID, strconv.FormatInt(s.articleID, 10))
}

func (s *AggregatorBlogClickTestSuite) ownerClick() {
	s.click(tests.OwnerID, digestChannelID)
}

// replyTexts returns the texts of the click replies and checks that none carries a token line.
func (s *AggregatorBlogClickTestSuite) replyTexts() []string {
	var texts []string
	for _, raw := range s.slack.Replies() {
		msg := parseSlackMessage(s.T(), raw)
		s.Empty(msg.Blocks, "a click reply has no token line")
		s.NotContains(msg.Text, tokenLinePrefix)
		texts = append(texts, msg.Text)
	}
	return texts
}

func (s *AggregatorBlogClickTestSuite) blogID(sitePage string) int64 {
	id, err := s.sources.IDBySiteURL(s.Ctx, sitePage)
	s.Require().NoError(err)
	return id
}

func (s *AggregatorBlogClickTestSuite) requireAddedWithFeed() int64 {
	id := s.blogID(s.blogPage())
	urls, err := s.sources.URLs(s.Ctx, id)
	s.Require().NoError(err)
	s.Equal(s.blogFeed(), urls.FeedURL.String)
	detail, err := s.sources.Detail(s.Ctx, s.blogFeed())
	s.Require().NoError(err)
	s.Equal(testsrepository.SourceDetail{Status: string(domain.SourceActive), Origin: string(domain.OriginUser)}, detail)
	return id
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickAddsTheBlogOfTheFeedNamedOnTheArticlePage() {
	s.serveArticleWithFeed()

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id := s.requireAddedWithFeed()
	s.Equal([]string{fmt.Sprintf("Added #%d %s (%s).", id, clickBlogTitle, s.blogPage())}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickAddsTheBlogOfAFeedAtACommonPathOfTheSite() {
	const commonFeedPath = "/feed.xml"
	s.feeds.Set(clickArticlePath, htmlType, fmt.Sprintf(clickArticlePageFmt, ""))
	s.feeds.Set(commonFeedPath, rssType, fmt.Sprintf(clickFeedFmt, clickBlogTitle, s.blogPage(), s.blogPage()))

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id := s.blogID(s.blogPage())
	urls, err := s.sources.URLs(s.Ctx, id)
	s.Require().NoError(err)
	s.Equal(s.feeds.URL()+commonFeedPath, urls.FeedURL.String)
	s.Equal([]string{fmt.Sprintf("Added #%d %s (%s).", id, clickBlogTitle, s.blogPage())}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickWithoutFeedAddsTheSiteRootThatListsThreeArticles() {
	s.serveArticleWithoutFeed(3)

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id := s.blogID(s.rootPage())
	urls, err := s.sources.URLs(s.Ctx, id)
	s.Require().NoError(err)
	s.False(urls.FeedURL.Valid)
	s.Equal([]string{fmt.Sprintf("Added #%d %s (%s).", id, clickRootTitle, s.rootPage())}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickWithoutFeedOnASiteRootOfTwoArticlesAddsNothing() {
	s.serveArticleWithoutFeed(2)

	s.ownerClick()

	s.Equal(1, s.CountRows("source"))
	s.Equal([]string{fmt.Sprintf("No feed and too few articles found at %s.", s.articleURL())}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickOnABlogListedByItsFeedRepliesAlreadyInTheList() {
	s.serveArticleWithFeed()
	_, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		FeedURL: s.blogFeed(), Title: clickBlogTitle, Status: string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	s.Equal([]string{clickAlreadyListed}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickOnABlogListedByItsPageRepliesAlreadyInTheList() {
	s.serveArticleWithFeed()
	_, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		SiteURL: s.blogPage(), Title: clickBlogTitle, Status: string(domain.SourcePaused),
	}, s.Clock.Now())
	s.Require().NoError(err)

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	s.Equal([]string{clickAlreadyListed}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorSecondClickAddsNoDuplicate() {
	s.serveArticleWithFeed()
	s.ownerClick()

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id := s.requireAddedWithFeed()
	s.Equal([]string{fmt.Sprintf("Added #%d %s (%s).", id, clickBlogTitle, s.blogPage()), clickAlreadyListed}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickBringsBackARemovedBlog() {
	s.serveArticleWithFeed()
	removedID, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		SiteURL: s.blogPage(), FeedURL: s.blogFeed(), Title: clickBlogTitle, Status: string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)
	s.Require().NoError(s.sources.MarkDeleted(s.Ctx, removedID, s.Clock.Now()))

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	deletedAt, err := s.sources.DeletedAt(s.Ctx, removedID)
	s.Require().NoError(err)
	s.False(deletedAt.Valid)
	s.Equal([]string{fmt.Sprintf("Added #%d %s (%s).", removedID, clickBlogTitle, s.blogPage())}, s.replyTexts())
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickIsTakenOnlyFromTheOwnerInTheDigestChannel() {
	s.serveArticleWithFeed()
	s.click(slackOtherUser, digestChannelID)
	s.click(tests.OwnerID, clickOtherChannel)

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	s.requireAddedWithFeed()
	s.Len(s.replyTexts(), 1)
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickOfAnotherUserAddsNothingAndGetsNoReply() {
	s.serveArticleWithFeed()

	s.click(slackOtherUser, digestChannelID)

	s.Equal(1, s.CountRows("source"))
	s.Empty(s.slack.Replies())
	s.ownerClick()
	s.Equal(2, s.CountRows("source"))
	s.Len(s.replyTexts(), 1)
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickInAnotherChannelAddsNothingAndGetsNoReply() {
	s.serveArticleWithFeed()

	s.click(tests.OwnerID, clickOtherChannel)

	s.Equal(1, s.CountRows("source"))
	s.Empty(s.slack.Replies())
	s.ownerClick()
	s.Equal(2, s.CountRows("source"))
	s.Len(s.replyTexts(), 1)
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickWithAValueThatIsNotANumberIsIgnored() {
	const notANumber = "abc"
	s.serveArticleWithFeed()

	s.clickWithValue(tests.OwnerID, digestChannelID, notANumber)

	s.Equal(1, s.CountRows("source"))
	s.Empty(s.slack.Replies())
	s.ownerClick()
	s.Equal(2, s.CountRows("source"))
	s.Len(s.replyTexts(), 1)
}

func (s *AggregatorBlogClickTestSuite) TestAggregatorClickOnAnUnknownArticleRepliesThatSomethingWentWrong() {
	s.serveArticleWithFeed()

	s.clickWithValue(tests.OwnerID, digestChannelID, clickUnknownArticle)

	s.Equal(1, s.CountRows("source"))
	s.Equal([]string{clickFailed}, s.replyTexts())
}
