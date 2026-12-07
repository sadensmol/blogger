package tests_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/llm"
	"github.com/sadensmol/blogger/internal/slackpost"
	"github.com/sadensmol/blogger/internal/usecase"
	"github.com/sadensmol/blogger/tests"
	testsrepository "github.com/sadensmol/blogger/tests/repository"
)

const (
	aggregatorFeedPath    = "/aggregator.xml"
	aggregatorTitle       = "Aggregator"
	aggregatorDescription = "A post."
	aggregatorReason      = "Matches Go."
	aggregatorTheme       = "go"
	addBlogButtonText     = "+ Add blog"
	emptyListedFeedFmt    = "/listed-%d.xml"
)

type aggregatorBlock struct {
	Type string `json:"type"`
	Text struct {
		Text string `json:"text"`
	} `json:"text"`
	Elements []struct {
		Type     string `json:"type"`
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
		Text     struct {
			Text string `json:"text"`
		} `json:"text"`
	} `json:"elements"`
}

type AggregatorBlogTestSuite struct {
	tests.Suite

	feeds    *tests.FakeFeeds
	slack    *tests.FakeSlack
	agents   *tests.FakeAgents
	sources  *testsrepository.Source
	versions *testsrepository.ProfileVersion
	digest   *usecase.Digest
	listed   int
}

func TestAggregatorBlogTestSuite(t *testing.T) {
	suite.Run(t, &AggregatorBlogTestSuite{})
}

func (s *AggregatorBlogTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.slack = tests.NewFakeSlack()
	s.agents = tests.NewFakeAgents(s.T())
	s.sources = testsrepository.NewSource(s.DB)
	s.versions = testsrepository.NewProfileVersion(s.DB)
	s.listed = 0
	s.digest = tests.NewApp(s.T(), tests.AppData{
		DB:          s.DB,
		Now:         s.Clock.Now,
		Agents:      s.agents,
		Backends:    []llm.Backend{llm.Claude},
		SlackURL:    s.slack.URL,
		ChannelID:   digestChannelID,
		ProfilePath: writeLearnedProfile(s.T()),
		Location:    time.UTC,
		DigestSize:  digestSize,
	}).Digest
	s.Require().NoError(s.versions.Insert(s.Ctx, string(domain.ProfileInit), s.Clock.Now().Add(-2*time.Hour)))
}

func (s *AggregatorBlogTestSuite) TearDownTest() {
	s.feeds.Close()
	s.slack.Close()
	s.Suite.TearDownTest()
}

// addSource adds a blog with the page sitePage whose feed on the fake server lists articleURLs.
func (s *AggregatorBlogTestSuite) addSource(sitePage string, articleURLs ...string) {
	var items strings.Builder
	for _, articleURL := range articleURLs {
		fmt.Fprintf(&items, datedItemFmt, articleURL, articleURL, s.Clock.Now().Add(-time.Hour).Format(time.RFC1123Z))
	}
	s.feeds.Set(aggregatorFeedPath, rssType, fmt.Sprintf(itemsFmt, items.String()))
	_, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		SiteURL: sitePage,
		FeedURL: s.feeds.URL() + aggregatorFeedPath,
		Title:   aggregatorTitle,
		Status:  string(domain.SourceActive),
	}, s.Clock.Now())
	s.Require().NoError(err)
}

// addListedBlog adds another blog with the page sitePage; its feed on the fake server lists no article.
func (s *AggregatorBlogTestSuite) addListedBlog(sitePage string, status domain.SourceStatus) int64 {
	s.listed++
	path := fmt.Sprintf(emptyListedFeedFmt, s.listed)
	s.feeds.Set(path, rssType, fmt.Sprintf(itemsFmt, ""))
	id, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
		SiteURL: sitePage,
		FeedURL: s.feeds.URL() + path,
		Title:   sitePage,
		Status:  string(status),
	}, s.Clock.Now())
	s.Require().NoError(err)
	return id
}

func (s *AggregatorBlogTestSuite) answerPicks(articleURLs ...string) {
	answerGoTags(s.agents, articleURLs...)
	picks := make([]map[string]any, 0, len(articleURLs))
	for _, articleURL := range articleURLs {
		picks = append(picks, map[string]any{
			"url": articleURL, "description": aggregatorDescription, "topics": []string{aggregatorTheme}, "reason": aggregatorReason,
		})
	}
	s.agents.Answer(llm.Claude, llm.SkillPickArticles, map[string]any{"picks": picks})
}

func (s *AggregatorBlogTestSuite) runDigest(articleURLs ...string) {
	s.answerPicks(articleURLs...)
	s.Require().NoError(s.digest.Run(s.Ctx, domain.RunKindDigestMorning))
	s.Require().Len(s.slack.Posted(), len(articleURLs)+1, "the header and one post per pick")
}

// pickText is the text of a pick post as it is posted before this change.
func pickText(articleURL, sitePage string) string {
	return fmt.Sprintf("*<%s|%s>*\n%s\n_<%s|%s> · %s_\nThemes: %s",
		articleURL, articleURL, aggregatorDescription, sitePage, aggregatorTitle, aggregatorReason, aggregatorTheme)
}

// postOf returns the form of the post that links articleURL and its slack ts.
func (s *AggregatorBlogTestSuite) postOf(articleURL string) (url.Values, string) {
	link := fmt.Sprintf("*<%s|", articleURL)
	for i, form := range s.slack.PostedForms() {
		if strings.HasPrefix(form.Get("text"), link) {
			return form, fmt.Sprintf("%d.000100", i+1)
		}
	}
	s.FailNow("no post links the article", articleURL)
	return nil, ""
}

func (s *AggregatorBlogTestSuite) articleID(articleURL string) int64 {
	var id int64
	s.Require().NoError(s.DB.QueryRowContext(s.Ctx, "SELECT id FROM article WHERE url = ?", articleURL).Scan(&id))
	return id
}

// requireAddBlogButton checks a post that keeps its text, shows it in sections and ends with one add-blog button.
func (s *AggregatorBlogTestSuite) requireAddBlogButton(articleURL, sitePage string) {
	form, ts := s.postOf(articleURL)
	text := pickText(articleURL, sitePage)
	s.Equal(text, form.Get("text"))
	s.Require().NotEmpty(form.Get("blocks"), "the post has blocks")
	var blocks []aggregatorBlock
	s.Require().NoError(json.Unmarshal([]byte(form.Get("blocks")), &blocks))
	s.Require().GreaterOrEqual(len(blocks), 2, "the text sections and the button")
	sections := make([]string, 0, len(blocks)-1)
	for _, block := range blocks[:len(blocks)-1] {
		s.Equal(string(slack.MBTSection), block.Type)
		sections = append(sections, block.Text.Text)
	}
	s.Equal(text, strings.Join(sections, "\n"))
	actions := blocks[len(blocks)-1]
	s.Equal(string(slack.MBTAction), actions.Type)
	s.Require().Len(actions.Elements, 1)
	button := actions.Elements[0]
	s.Equal("button", button.Type)
	s.Equal(slackpost.AddArticleBlogAction, button.ActionID)
	s.Equal(strconv.FormatInt(s.articleID(articleURL), 10), button.Value)
	s.Equal(addBlogButtonText, button.Text.Text)
	s.Subset(s.slack.Reactions(), []string{fmt.Sprintf("%s:+1", ts), fmt.Sprintf("%s:-1", ts)})
}

// requireNoButton checks a post that is exactly as before this change: its text and no blocks.
func (s *AggregatorBlogTestSuite) requireNoButton(articleURL, sitePage string) {
	form, ts := s.postOf(articleURL)
	s.Equal(pickText(articleURL, sitePage), form.Get("text"))
	s.Empty(form.Get("blocks"))
	s.Subset(s.slack.Reactions(), []string{fmt.Sprintf("%s:+1", ts), fmt.Sprintf("%s:-1", ts)})
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOnAnotherSiteHasTheAddBlogButton() {
	const (
		hackerNews = "https://news.ycombinator.com/"
		story      = "https://blog.example.com/posts/databases"
	)
	s.addSource(hackerNews, story)

	s.runDigest(story)

	s.requireAddBlogButton(story, hackerNews)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOnASubdomainOfItsBlogHasTheAddBlogButton() {
	const (
		blogPage = "https://example.com/"
		article  = "https://blog.example.com/posts/compilers"
	)
	s.addSource(blogPage, article)

	s.runDigest(article)

	s.requireAddBlogButton(article, blogPage)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOnItsOwnBlogHasNoButton() {
	const (
		blogPage = "https://example.com/blog"
		own      = "https://example.com/posts/own"
		foreign  = "https://elsewhere.example.org/posts/foreign"
	)
	s.addSource(blogPage, own, foreign)

	s.runDigest(own, foreign)

	s.requireNoButton(own, blogPage)
	s.requireAddBlogButton(foreign, blogPage)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOnTheWWWHostOfItsBlogHasNoButton() {
	const (
		blogPage = "https://example.com/"
		own      = "https://www.example.com/posts/own"
		foreign  = "https://elsewhere.example.org/posts/foreign"
	)
	s.addSource(blogPage, own, foreign)

	s.runDigest(own, foreign)

	s.requireNoButton(own, blogPage)
	s.requireAddBlogButton(foreign, blogPage)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOnMediumHasTheButtonOnlyUnderAnotherFirstPathPart() {
	const (
		publication = "https://medium.com/some-publication"
		own         = "https://medium.com/some-publication/own-post-1a2b3c"
		author      = "https://medium.com/@alice/a-post-4d5e6f"
	)
	s.addSource(publication, own, author)

	s.runDigest(own, author)

	s.requireNoButton(own, publication)
	s.requireAddBlogButton(author, publication)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAMediumSubdomainArticleHasTheAddBlogButton() {
	const (
		publication = "https://medium.com/some-publication"
		subdomain   = "https://alice.medium.com/a-post-7a8b9c"
	)
	s.addSource(publication, subdomain)

	s.runDigest(subdomain)

	s.requireAddBlogButton(subdomain, publication)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOnAListedBlogHasNoButton() {
	const (
		hackerNews = "https://news.ycombinator.com/"
		onActive   = "https://active.example.com/posts/a"
		onTrial    = "https://trial.example.com/posts/b"
		onPaused   = "https://paused.example.com/posts/c"
		unlisted   = "https://unlisted.example.com/posts/d"
	)
	s.addSource(hackerNews, onActive, onTrial, onPaused, unlisted)
	s.addListedBlog("https://active.example.com/", domain.SourceActive)
	s.addListedBlog("https://trial.example.com/blog", domain.SourceTrial)
	s.addListedBlog("https://www.paused.example.com/", domain.SourcePaused)

	s.runDigest(onActive, onTrial, onPaused, unlisted)

	s.requireNoButton(onActive, hackerNews)
	s.requireNoButton(onTrial, hackerNews)
	s.requireNoButton(onPaused, hackerNews)
	s.requireAddBlogButton(unlisted, hackerNews)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOfAListedMediumAuthorHasNoButton() {
	const (
		publication = "https://medium.com/some-publication"
		listed      = "https://medium.com/@listed/a-post-1a2b3c"
		unlisted    = "https://medium.com/@unlisted/a-post-4d5e6f"
	)
	s.addSource(publication, listed, unlisted)
	s.addListedBlog("https://medium.com/@listed", domain.SourceActive)

	s.runDigest(listed, unlisted)

	s.requireNoButton(listed, publication)
	s.requireAddBlogButton(unlisted, publication)
}

func (s *AggregatorBlogTestSuite) TestAggregatorPostOfAnArticleOnARemovedBlogHasTheAddBlogButton() {
	const (
		hackerNews = "https://news.ycombinator.com/"
		onRemoved  = "https://removed.example.com/posts/a"
	)
	s.addSource(hackerNews, onRemoved)
	removedID := s.addListedBlog("https://removed.example.com/", domain.SourceActive)
	s.Require().NoError(s.sources.MarkDeleted(s.Ctx, removedID, s.Clock.Now()))

	s.runDigest(onRemoved)

	s.requireAddBlogButton(onRemoved, hackerNews)
}
