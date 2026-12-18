package tests_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/blogger/internal/config"
	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/llm"
	"github.com/sadensmol/blogger/internal/usecase"
	"github.com/sadensmol/blogger/tests"
	testsrepository "github.com/sadensmol/blogger/tests/repository"
)

const (
	regressionChannelID  = "C1"
	regressionRSSFmt     = `<?xml version="1.0"?><rss version="2.0"><channel><title>Blog</title><link>http://example.test</link>%s</channel></rss>`
	regressionItemFmt    = `<item><title>%s</title><link>%s</link><pubDate>%s</pubDate></item>`
	regressionProfileFmt = "## My notes\nGo\n\n## Learned\nLikes small tools.\n"
	regressionPerBlogCap = 5
)

type DigestSizeRegressionTestSuite struct {
	tests.Suite

	feeds       *tests.FakeFeeds
	slack       *tests.FakeSlack
	agents      *tests.FakeAgents
	profilePath string
	sources     *testsrepository.Source
	versions    *testsrepository.ProfileVersion
	articleURLs []string
}

func TestDigestSizeRegressionTestSuite(t *testing.T) {
	suite.Run(t, &DigestSizeRegressionTestSuite{})
}

func (s *DigestSizeRegressionTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.slack = tests.NewFakeSlack()
	s.agents = tests.NewFakeAgents(s.T())
	s.profilePath = filepath.Join(s.T().TempDir(), "interests.md")
	s.sources = testsrepository.NewSource(s.DB)
	s.versions = testsrepository.NewProfileVersion(s.DB)
	s.articleURLs = nil
}

func (s *DigestSizeRegressionTestSuite) TearDownTest() {
	s.feeds.Close()
	s.slack.Close()
	s.Suite.TearDownTest()
}

func (s *DigestSizeRegressionTestSuite) setSlackEnv() {
	s.T().Setenv("SLACK_BOT_TOKEN", "bot")
	s.T().Setenv("SLACK_APP_TOKEN", "app")
	s.T().Setenv("SLACK_CHANNEL_ID", regressionChannelID)
	s.T().Setenv("SLACK_OWNER_USER_ID", tests.OwnerID)
}

func (s *DigestSizeRegressionTestSuite) newDigest(size int) *usecase.Digest {
	location, err := time.LoadLocation("Europe/Berlin")
	s.Require().NoError(err)
	return tests.NewApp(s.T(), tests.AppData{
		DB:          s.DB,
		Now:         s.Clock.Now,
		Agents:      s.agents,
		Backends:    []llm.Backend{llm.Claude, llm.Codex},
		SlackURL:    s.slack.URL,
		ChannelID:   regressionChannelID,
		ProfilePath: s.profilePath,
		Location:    location,
		DigestSize:  size,
	}).Digest
}

func (s *DigestSizeRegressionTestSuite) seedBlogs(blogs, perBlog int) {
	s.articleURLs = nil
	for blog := 1; blog <= blogs; blog++ {
		feedPath := fmt.Sprintf("/regression-blog-%d.xml", blog)
		var items strings.Builder
		for item := 1; item <= perBlog; item++ {
			name := fmt.Sprintf("r%d-%d", blog, item)
			url := fmt.Sprintf("%s/%s", s.feeds.URL(), name)
			published := s.Clock.Now().Add(-time.Duration(blog*10+item) * time.Minute).Format(time.RFC1123Z)
			fmt.Fprintf(&items, regressionItemFmt, name, url, published)
			s.articleURLs = append(s.articleURLs, url)
		}
		s.feeds.Set(feedPath, "application/rss+xml", fmt.Sprintf(regressionRSSFmt, items.String()))
		_, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
			FeedURL: fmt.Sprintf("%s%s", s.feeds.URL(), feedPath),
			Status:  string(domain.SourceActive),
		}, s.Clock.Now())
		s.Require().NoError(err)
	}
	s.Require().NoError(os.WriteFile(s.profilePath, []byte(regressionProfileFmt), 0o644))
	s.Require().NoError(s.versions.Insert(s.Ctx, string(domain.ProfileInit), s.Clock.Now().Add(-2*time.Hour)))
}

func (s *DigestSizeRegressionTestSuite) answerPicks(backend llm.Backend, count int) {
	tagged := make([]map[string]any, 0, len(s.articleURLs))
	for _, url := range s.articleURLs {
		tagged = append(tagged, map[string]any{"url": url, "tags": []string{"go"}})
	}
	s.agents.Answer(llm.Claude, llm.SkillTagArticles, map[string]any{"articles": tagged})

	picks := make([]map[string]any, 0, count)
	for i := range count {
		picks = append(picks, map[string]any{
			"url":         s.articleURLs[i],
			"description": fmt.Sprintf("Summary %d.", i+1),
			"topics":      []string{"go"},
			"reason":      "Matches Go.",
		})
	}
	s.agents.Answer(backend, llm.SkillPickArticles, map[string]any{"picks": picks})
}

func (s *DigestSizeRegressionTestSuite) pickInput() (minCount, maxCount, candidates int) {
	var input struct {
		Min        int `json:"min"`
		Max        int `json:"max"`
		Candidates []struct {
			URL string `json:"url"`
		} `json:"candidates"`
	}
	s.Require().NoError(json.Unmarshal(s.agents.Input(llm.Claude, llm.SkillPickArticles), &input))
	return input.Min, input.Max, len(input.Candidates)
}

func (s *DigestSizeRegressionTestSuite) TestExplicitDigestSizeOverrideIsHonored() {
	cases := []struct {
		name  string
		value string
		want  int
	}{
		{name: "lower override of 3", value: "3", want: 3},
		{name: "legacy override of 5", value: "5", want: 5},
		{name: "higher override of 15", value: "15", want: 15},
	}
	for _, tt := range cases {
		s.Run(tt.name, func() {
			s.TearDownTest()
			s.SetupTest()
			s.setSlackEnv()
			s.T().Setenv("BLOGGER_DIGEST_SIZE", tt.value)

			cfg, err := config.LoadServe()
			s.Require().NoError(err)
			s.Equal(tt.want, cfg.DigestSize)

			digest := s.newDigest(cfg.DigestSize)
			s.seedBlogs(4, 4)
			s.answerPicks(llm.Claude, tt.want)

			err = digest.Run(s.Ctx, domain.RunKindDigestMorning)

			s.Require().NoError(err)
			minPicks, maxPicks, _ := s.pickInput()
			s.Equal(0, minPicks)
			s.Equal(tt.want, maxPicks)
			s.Equal(tt.want, s.CountRows("post"))
		})
	}
}

func (s *DigestSizeRegressionTestSuite) TestExplicitDigestSizeOverrideRejectsOverLimitOnShow() {
	const (
		overrideVal = "3"
		wantMax     = 3
	)
	s.setSlackEnv()
	s.T().Setenv("BLOGGER_DIGEST_SIZE", overrideVal)
	cfg, err := config.LoadServe()
	s.Require().NoError(err)
	s.Require().Equal(wantMax, cfg.DigestSize)

	digest := s.newDigest(cfg.DigestSize)
	s.seedBlogs(1, 4)
	s.answerPicks(llm.Claude, wantMax+1)
	s.answerPicks(llm.Codex, wantMax+1)

	err = digest.Run(s.Ctx, domain.RunKindDigestShow)

	s.Require().ErrorIs(err, llm.ErrAllBackendsFailed)
	minPicks, maxPicks, _ := s.pickInput()
	s.Equal(1, minPicks)
	s.Equal(wantMax, maxPicks)
	s.Equal(0, s.CountRows("post"))
}

func (s *DigestSizeRegressionTestSuite) TestInvalidDigestSizeOverridesFail() {
	cases := []struct {
		name           string
		value          string
		checkKeyInText bool
	}{
		{name: "zero value", value: "0", checkKeyInText: true},
		{name: "negative value", value: "-1", checkKeyInText: true},
		{name: "non numeric value", value: "abc"},
		{name: "whitespace value", value: " "},
	}
	for _, tt := range cases {
		s.Run(tt.name, func() {
			s.setSlackEnv()
			s.T().Setenv("BLOGGER_DIGEST_SIZE", tt.value)

			_, err := config.LoadServe()

			s.Require().Error(err)
			if tt.checkKeyInText {
				s.ErrorContains(err, "BLOGGER_DIGEST_SIZE")
			}
		})
	}
}

func (s *DigestSizeRegressionTestSuite) TestSingleBlogStillCapsAtFiveCandidatesWithDefaultTen() {
	cases := []struct {
		name    string
		kind    domain.RunKind
		wantMin int
	}{
		{name: "morning digest", kind: domain.RunKindDigestMorning},
		{name: "show digest", kind: domain.RunKindDigestShow, wantMin: 1},
	}
	for _, tt := range cases {
		s.Run(tt.name, func() {
			s.TearDownTest()
			s.SetupTest()
			s.setSlackEnv()
			s.T().Setenv("BLOGGER_DIGEST_SIZE", "")
			s.Require().NoError(os.Unsetenv("BLOGGER_DIGEST_SIZE"))
			cfg, err := config.LoadServe()
			s.Require().NoError(err)
			s.Require().Equal(10, cfg.DigestSize)

			digest := s.newDigest(cfg.DigestSize)
			s.seedBlogs(1, 8)
			s.answerPicks(llm.Claude, 1)

			err = digest.Run(s.Ctx, tt.kind)

			s.Require().NoError(err)
			minPicks, maxPicks, candidates := s.pickInput()
			s.Equal(tt.wantMin, minPicks)
			s.Equal(10, maxPicks)
			s.Equal(regressionPerBlogCap, candidates)
		})
	}
}
