package tests_test

import (
	"encoding/json"
	"fmt"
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
	fallbackArticlePath = "/posts/gone"
	fallbackFeedPath    = "/feed.xml"
	fallbackBlogPath    = "/blog"
	fallbackBlogTitle   = "Fallback Blog"
	fallbackFeedFmt     = `<?xml version="1.0"?><rss version="2.0"><channel><title>%s</title><link>%s</link><item><title>One</title><link>%s/one</link></item></channel></rss>`
)

// AddBlogFallbackTestSuite clicks the add-blog button of an article whose page cannot be read.
type AddBlogFallbackTestSuite struct {
	tests.Suite

	feeds     *tests.FakeFeeds
	slack     *tests.FakeSlack
	sources   *testsrepository.Source
	handler   *controllerslack.Handler
	articleID int64
}

func TestAddBlogFallbackTestSuite(t *testing.T) {
	suite.Run(t, &AddBlogFallbackTestSuite{})
}

func (s *AddBlogFallbackTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.slack = tests.NewFakeSlack()
	s.sources = testsrepository.NewSource(s.DB)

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
		SiteURL: "https://news.ycombinator.com/", FeedURL: "https://news.ycombinator.com/rss", Status: string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)
	s.articleID, err = testsrepository.NewArticle(s.DB).Insert(s.Ctx, testsrepository.ArticleRow{
		SourceID: sourceID, URL: s.feeds.URL() + fallbackArticlePath, PublishedAt: s.Clock.Now(), Now: s.Clock.Now(),
	})
	s.Require().NoError(err)
}

func (s *AddBlogFallbackTestSuite) TearDownTest() {
	s.handler.Wait()
	s.feeds.Close()
	s.slack.Close()
	s.Suite.TearDownTest()
}

func (s *AddBlogFallbackTestSuite) ownerClick() {
	payload := fmt.Sprintf(`{"type":"block_actions","user":{"id":%q},"channel":{"id":%q},"response_url":%q,`+
		`"actions":[{"type":"button","block_id":"b1","action_id":%q,"value":"%d"}]}`,
		tests.OwnerID, digestChannelID, s.slack.URL+"/response/click", slackpost.AddArticleBlogAction, s.articleID)
	var cb slack.InteractionCallback
	s.Require().NoError(json.Unmarshal([]byte(payload), &cb))

	s.handler.BlockActions(s.Ctx, cb)
	s.handler.Wait()
}

func (s *AddBlogFallbackTestSuite) replyText() string {
	replies := s.slack.Replies()
	s.Require().Len(replies, 1)
	return parseSlackMessage(s.T(), replies[0]).Text
}

func (s *AddBlogFallbackTestSuite) TestClickOnAnUnreadableArticlePageAddsTheBlogOfTheFeedOfItsSite() {
	blogPage := s.feeds.URL() + fallbackBlogPath
	s.feeds.Set(fallbackFeedPath, rssType, fmt.Sprintf(fallbackFeedFmt, fallbackBlogTitle, blogPage, blogPage))

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id, err := s.sources.IDBySiteURL(s.Ctx, blogPage)
	s.Require().NoError(err)
	urls, err := s.sources.URLs(s.Ctx, id)
	s.Require().NoError(err)
	s.Equal(s.feeds.URL()+fallbackFeedPath, urls.FeedURL.String)
	s.Equal(fmt.Sprintf("Added #%d %s (%s).", id, fallbackBlogTitle, blogPage), s.replyText())
}

func (s *AddBlogFallbackTestSuite) TestClickOnAnUnreadableArticlePageAddsTheSiteRootThatListsThreeArticles() {
	var links strings.Builder
	for i := range 3 {
		fmt.Fprintf(&links, `<a href="/posts/post-%d">Post %d</a>`, i, i)
	}
	s.feeds.Set("/", htmlType, fmt.Sprintf(`<html><head><title>%s</title></head><body>%s</body></html>`, fallbackBlogTitle, links.String()))

	s.ownerClick()

	s.Equal(2, s.CountRows("source"))
	id, err := s.sources.IDBySiteURL(s.Ctx, s.feeds.URL()+"/")
	s.Require().NoError(err)
	s.Equal(fmt.Sprintf("Added #%d %s (%s).", id, fallbackBlogTitle, s.feeds.URL()+"/"), s.replyText())
}

func (s *AddBlogFallbackTestSuite) TestClickOnAnUnreadableArticlePageOfAnUnreadableSiteAddsNothing() {
	s.ownerClick()

	s.Equal(1, s.CountRows("source"))
	s.Equal("Something went wrong. See the logs.", s.replyText())
}
