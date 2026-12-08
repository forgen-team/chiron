//go:build !slackmcp

package collector

import (
	"flag"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
)

// The public build reads the Slack token from --slack-token-file or
// CHIRON_SLACK_TOKEN only.

type slackMCPOptions struct{}

func defaultSlackMCPOptions(string) slackMCPOptions { return slackMCPOptions{} }

type slackMCPSource struct{}

// fallback: no token file or environment variable means Slack is not set up here.
func (slackMCPSource) fallback() (string, error) {
	return "", fmt.Errorf("%w%s", ErrNoSlackToken, i18n.T("collector.no_slack_token_hint", SlackTokenEnv))
}

// Usage parts: no --slack-config.
func slackConfigSynopsis() string { return "" }

func slackConfigHelp() string { return "" }

func slackTokenOrder() string { return i18n.T("collector.token_order") }

// slackMCPFlag registers nothing (no --slack-config in the public build).
func slackMCPFlag(*flag.FlagSet, Options) func() (slackMCPSource, []string) {
	return func() (slackMCPSource, []string) { return slackMCPSource{}, nil }
}
