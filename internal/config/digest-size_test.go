package config_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sadensmol/blogger/internal/config"
)

const wantDefaultDigestSize = 10

func setRequiredServeEnv(t *testing.T) {
	t.Helper()
	t.Setenv("SLACK_BOT_TOKEN", "bot")
	t.Setenv("SLACK_APP_TOKEN", "app")
	t.Setenv("SLACK_CHANNEL_ID", "C1")
	t.Setenv("SLACK_OWNER_USER_ID", "U1")
}

func TestLoadServeDefaultDigestSizeIsTen(t *testing.T) {
	setRequiredServeEnv(t)
	t.Setenv("BLOGGER_DIGEST_SIZE", "")
	require.NoError(t, os.Unsetenv("BLOGGER_DIGEST_SIZE"))

	cfg, err := config.LoadServe()

	require.NoError(t, err)
	require.Equal(t, wantDefaultDigestSize, cfg.DigestSize)
}

func TestLoadServeEmptyDigestSizeUsesDefaultTen(t *testing.T) {
	setRequiredServeEnv(t)
	t.Setenv("BLOGGER_DIGEST_SIZE", "")

	cfg, err := config.LoadServe()

	require.NoError(t, err)
	require.Equal(t, wantDefaultDigestSize, cfg.DigestSize)
}
