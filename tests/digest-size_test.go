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
	digestSizeChannelID    = "C1"
	digestSizeWantDefault  = 10
	digestSizeBlogsCount   = 3
	digestSizePerBlog      = 4
	digestSizeRSSFmt       = `<?xml version="1.0"?><rss version="2.0"><channel><title>Blog</title><link>http://example.test</link>%s</channel></rss>`
	digestSizeItemFmt      = `<item><title>%s</title><link>%s</link><pubDate>%s</pubDate></item>`
	digestSizeProfileFmt   = "## My notes\nGo\n\n## Learned\nLikes small tools.\n"
	digestSizeNothingLine  = "Nothing worth reading today."
	digestSizeFailureLine  = "Digest failed: no agent could pick articles. See the logs."
	digestSizeSettingsPath = "../deploy/settings.env"
)

type DigestSizeTestSuite struct {
	tests.Suite

	feeds       *tests.FakeFeeds
	slack       *tests.FakeSlack
	agents      *tests.FakeAgents
	profilePath string
	sources     *testsrepository.Source
	versions    *testsrepository.ProfileVersion
	digest      *usecase.Digest
	articleURLs []string
}

func TestDigestSizeTestSuite(t *testing.T) {
	suite.Run(t, &DigestSizeTestSuite{})
}

func (s *DigestSizeTestSuite) SetupTest() {
	s.Suite.SetupTest()
	s.feeds = tests.NewFakeFeeds()
	s.slack = tests.NewFakeSlack()
	s.agents = tests.NewFakeAgents(s.T())
	s.profilePath = filepath.Join(s.T().TempDir(), "interests.md")
	s.sources = testsrepository.NewSource(s.DB)
	s.versions = testsrepository.NewProfileVersion(s.DB)
	s.articleURLs = nil

	s.setRequiredSlackEnv()
	s.T().Setenv("BLOGGER_DIGEST_SIZE", "")
	s.Require().NoError(os.Unsetenv("BLOGGER_DIGEST_SIZE"))
	cfg, err := config.LoadServe()
	s.Require().NoError(err)

	location, err := time.LoadLocation("Europe/Berlin")
	s.Require().NoError(err)
	app := tests.NewApp(s.T(), tests.AppData{
		DB:          s.DB,
		Now:         s.Clock.Now,
		Agents:      s.agents,
		Backends:    []llm.Backend{llm.Claude, llm.Codex},
		SlackURL:    s.slack.URL,
		ChannelID:   digestSizeChannelID,
		ProfilePath: s.profilePath,
		Location:    location,
		DigestSize:  cfg.DigestSize,
	})
	s.digest = app.Digest
}

func (s *DigestSizeTestSuite) TearDownTest() {
	s.feeds.Close()
	s.slack.Close()
	s.Suite.TearDownTest()
}

func (s *DigestSizeTestSuite) setRequiredSlackEnv() {
	s.T().Setenv("SLACK_BOT_TOKEN", "bot")
	s.T().Setenv("SLACK_APP_TOKEN", "app")
	s.T().Setenv("SLACK_CHANNEL_ID", digestSizeChannelID)
	s.T().Setenv("SLACK_OWNER_USER_ID", tests.OwnerID)
}

func (s *DigestSizeTestSuite) seedCandidates() {
	for blog := 1; blog <= digestSizeBlogsCount; blog++ {
		feedPath := fmt.Sprintf("/digest-size-blog-%d.xml", blog)
		var items strings.Builder
		for item := 1; item <= digestSizePerBlog; item++ {
			name := fmt.Sprintf("b%d-a%d", blog, item)
			url := fmt.Sprintf("%s/%s", s.feeds.URL(), name)
			published := s.Clock.Now().Add(-time.Duration(blog*10+item) * time.Minute).Format(time.RFC1123Z)
			fmt.Fprintf(&items, digestSizeItemFmt, name, url, published)
			s.articleURLs = append(s.articleURLs, url)
		}
		s.feeds.Set(feedPath, "application/rss+xml", fmt.Sprintf(digestSizeRSSFmt, items.String()))
		_, err := s.sources.Insert(s.Ctx, testsrepository.SourceRow{
			FeedURL: fmt.Sprintf("%s%s", s.feeds.URL(), feedPath),
			Status:  string(domain.SourceActive),
		}, s.Clock.Now())
		s.Require().NoError(err)
	}
	s.Require().NoError(os.WriteFile(s.profilePath, []byte(digestSizeProfileFmt), 0o644))
	s.Require().NoError(s.versions.Insert(s.Ctx, string(domain.ProfileInit), s.Clock.Now().Add(-2*time.Hour)))
}

func (s *DigestSizeTestSuite) answerPicks(backend llm.Backend, count int) {
	tagged := make([]map[string]any, 0, len(s.articleURLs))
	for _, url := range s.articleURLs {
		tagged = append(tagged, map[string]any{"url": url, "tags": []string{"go"}})
	}
	s.agents.Answer(llm.Claude, llm.SkillTagArticles, map[string]any{"articles": tagged})

	picks := make([]map[string]any, 0, count)
	for i := range count {
		picks = append(picks, map[string]any{
			"url":         s.articleURLs[i],
			"description": fmt.Sprintf("Article %d summary.", i+1),
			"topics":      []string{"go"},
			"reason":      "Matches Go.",
		})
	}
	s.agents.Answer(backend, llm.SkillPickArticles, map[string]any{"picks": picks})
}

func (s *DigestSizeTestSuite) pickCountInput() (int, int) {
	var input struct {
		Min int `json:"min"`
		Max int `json:"max"`
	}
	s.Require().NoError(json.Unmarshal(s.agents.Input(llm.Claude, llm.SkillPickArticles), &input))
	return input.Min, input.Max
}

func (s *DigestSizeTestSuite) readDeploySettings() [][2]string {
	raw, err := os.ReadFile(digestSizeSettingsPath)
	s.Require().NoError(err)
	var pairs [][2]string
	for line := range strings.Lines(string(raw)) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, "=")
		s.Require().True(ok, "malformed settings line: %q", trimmed)
		pairs = append(pairs, [2]string{strings.TrimSpace(key), strings.TrimSpace(val)})
	}
	return pairs
}

func (s *DigestSizeTestSuite) TestMorningDefaultConfigAsksForTenAndPostsTenPicks() {
	s.seedCandidates()
	s.answerPicks(llm.Claude, digestSizeWantDefault)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestMorning)

	s.Require().NoError(err)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(0, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	posted := s.slack.Posted()
	s.Require().Len(posted, digestSizeWantDefault+1)
	s.Equal("Your reading for Sat, 14 Nov: 10 picks", posted[0])
	for i := range digestSizeWantDefault {
		s.Contains(posted[i+1], s.articleURLs[i])
	}
	s.Len(s.slack.Reactions(), digestSizeWantDefault*2)
	s.Equal(digestSizeWantDefault, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestMorningDefaultConfigAllowsZeroPicksWithMaxTen() {
	s.seedCandidates()
	s.answerPicks(llm.Claude, 0)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestMorning)

	s.Require().NoError(err)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(0, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	s.Equal([]string{digestSizeNothingLine}, s.slack.Posted())
	s.Equal(0, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestMorningDefaultConfigRejectsElevenPicks() {
	const overLimit = digestSizeWantDefault + 1
	s.seedCandidates()
	s.answerPicks(llm.Claude, overLimit)
	s.answerPicks(llm.Codex, overLimit)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestMorning)

	s.Require().ErrorIs(err, llm.ErrAllBackendsFailed)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(0, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	s.Equal([]string{digestSizeFailureLine}, s.slack.Posted())
	s.Equal(0, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestShowDefaultConfigAsksForOneToTenAndPostsTenPicks() {
	s.seedCandidates()
	s.answerPicks(llm.Claude, digestSizeWantDefault)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestShow)

	s.Require().NoError(err)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(1, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	posted := s.slack.Posted()
	s.Require().Len(posted, digestSizeWantDefault+1)
	s.Equal("On request: 10 picks", posted[0])
	for i := range digestSizeWantDefault {
		s.Contains(posted[i+1], s.articleURLs[i])
	}
	s.Len(s.slack.Reactions(), digestSizeWantDefault*2)
	s.Equal(digestSizeWantDefault, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestShowDefaultConfigAcceptsOnePickWithMaxTen() {
	const minRequired = 1
	s.seedCandidates()
	s.answerPicks(llm.Claude, minRequired)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestShow)

	s.Require().NoError(err)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(minRequired, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	posted := s.slack.Posted()
	s.Require().Len(posted, minRequired+1)
	s.Equal("On request: 1 pick", posted[0])
	s.Contains(posted[1], s.articleURLs[0])
	s.Equal(minRequired, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestShowDefaultConfigRejectsZeroPicks() {
	s.seedCandidates()
	s.answerPicks(llm.Claude, 0)
	s.answerPicks(llm.Codex, 0)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestShow)

	s.Require().ErrorIs(err, llm.ErrAllBackendsFailed)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(1, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	s.Empty(s.slack.Posted())
	s.Equal(0, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestShowDefaultConfigRejectsElevenPicks() {
	const overLimit = digestSizeWantDefault + 1
	s.seedCandidates()
	s.answerPicks(llm.Claude, overLimit)
	s.answerPicks(llm.Codex, overLimit)

	err := s.digest.Run(s.Ctx, domain.RunKindDigestShow)

	s.Require().ErrorIs(err, llm.ErrAllBackendsFailed)
	minPicks, maxPicks := s.pickCountInput()
	s.Equal(1, minPicks)
	s.Equal(digestSizeWantDefault, maxPicks)
	s.Empty(s.slack.Posted())
	s.Equal(0, s.CountRows("post"))
}

func (s *DigestSizeTestSuite) TestDeploySettingsEnvLoadsDigestSizeTen() {
	s.setRequiredSlackEnv()
	for _, pair := range s.readDeploySettings() {
		s.T().Setenv(pair[0], pair[1])
	}

	cfg, err := config.LoadServe()

	s.Require().NoError(err)
	s.Equal(digestSizeWantDefault, cfg.DigestSize)
	s.Equal("10:00", cfg.DigestTime)
	s.Equal("Asia/Tbilisi", cfg.TimeZone)
	s.Equal(365, cfg.HistoryDays)
	s.Equal(168*time.Hour, cfg.RepeatAfter)
	s.Equal(3, cfg.RepeatMax)
	s.Equal("claude,codex,codex-oss", cfg.Backends)
	s.Empty(cfg.LocalModel)
}

func (s *DigestSizeTestSuite) TestDeploySettingsEnvHasSingleDigestSizeTenEntry() {
	var values []string
	for _, pair := range s.readDeploySettings() {
		if pair[0] == "BLOGGER_DIGEST_SIZE" {
			values = append(values, pair[1])
		}
	}

	s.Equal([]string{"10"}, values)
}
