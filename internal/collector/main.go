// Package collector is the Mac Slack collector (`chiron collect slack`). It reads the owner's Slack user token —
// from --slack-token-file or CHIRON_SLACK_TOKEN (with -tags slackmcp also the
// Slack MCP config, read only) — and calls only the allowlisted read methods (search.messages,
// users.info, users.list, auth.test). It drops DMs, group DMs and bot messages
// in code and uploads the member's channel messages to chiron
// (/v1/collect/slack) with the collector token; once a day it also uploads
// the workspace directory and mention counts for 팀원 추가 (no message text).
// With a calendar token file (--calendar-setup) it also reads the owner's
// Google Calendar read only and uploads the 1:1s' id·start·end·member only.
// No AI is involved; chiron pseudonymizes before any candidate extraction.
package collector

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/forgen-team/chiron/internal/config"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// Options are the paths and clients of one invocation (tests replace them).
type Options struct {
	ConfigPath      string // collector.json
	slackMCPOptions        // SlackConfigPath with -tags slackmcp (slackmcp.go)
	Home            string
	Exe             string
	SlackAPI        string // "" = DefaultSlackAPI
	// GitHubTokenPath is the read-only GitHub token file (CX 피드백); CHIRON_GITHUB_TOKEN wins.
	GitHubTokenPath string
	GitHubAPI       string // "" = DefaultGitHubAPI (or https://<host>/api/v3/ for GitHub Enterprise Server)
	// GitLabTokenPath·BitbucketTokenPath are the code host token files (0600); CHIRON_GITLAB_TOKEN·CHIRON_BITBUCKET_TOKEN win.
	GitLabTokenPath    string
	BitbucketTokenPath string
	// GitLabAPI·BitbucketAPI replace the API base in tests ("" = gitlab.com / api.bitbucket.org or the self-hosted host).
	GitLabAPI    string
	BitbucketAPI string
	// RunCLI prints a CLI's stored token (`gh auth token`, `glab config get token`); nil = never run a CLI (tests).
	RunCLI RunCLI
	// JiraTokenPath is the Jira token file ("email:api-token", 0600); CHIRON_JIRA_TOKEN wins. Missing = no Jira.
	JiraTokenPath string
	JiraAPI       string // "" = https://<site> from chiron's reading scope
	// CalendarTokenPath is the Google Calendar token file (0600, --calendar-setup); missing = no calendar.
	CalendarTokenPath string
	// Google endpoints ("" = the real ones) and the browser opener of --calendar-setup (tests replace them).
	GoogleAuthURL, GoogleTokenURL, GoogleAPI string
	OpenURL                                  func(string) error
	SetupTimeout                             time.Duration
	Now                                      func() time.Time
	// Getenv reads CHIRON_SLACK_TOKEN and the code host and Jira tokens (tests replace it); nil = os.Getenv.
	Getenv func(string) string
	// Notify shows the 09:00 daily summary (맥 알림, notify.go); nil = none (not a Mac, tests).
	Notify Notifier
	// GOOS decides whether the hourly run looks for the 5-minute check job (darwin only); "" in tests = skip.
	GOOS string
}

// SlackTokenEnv is the environment variable a Slack user token can come from.
const SlackTokenEnv = "CHIRON_SLACK_TOKEN"

func defaultOptions() Options {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	return Options{
		ConfigPath:         filepath.Join(config.DefaultDataDir(), "collector.json"),
		slackMCPOptions:    defaultSlackMCPOptions(home),
		GitHubTokenPath:    filepath.Join(config.DefaultDataDir(), "github-token"),
		JiraTokenPath:      filepath.Join(config.DefaultDataDir(), "jira-token"),
		GitLabTokenPath:    filepath.Join(config.DefaultDataDir(), "gitlab-token"),
		BitbucketTokenPath: filepath.Join(config.DefaultDataDir(), "bitbucket-token"),
		RunCLI:             execCLI,
		CalendarTokenPath:  filepath.Join(config.DefaultDataDir(), "google-calendar.json"),
		Home:               home, Exe: exe, Now: time.Now, Getenv: os.Getenv,
		Notify: notifierFor(runtime.GOOS, runCommand),
		GOOS:   runtime.GOOS,
	}
}

// usage is the help text of `chiron collect slack`. The Slack method name is
// passed in so that it stays in this package (principle test: only the
// collector names conversations.history).
func usage() string {
	return i18n.T("collector.usage", slackConfigSynopsis(), "conversations.history", slackConfigHelp(), slackTokenOrder())
}

// Main runs `chiron collect …` and returns the exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return run(defaultOptions(), args, stdin, stdout, stderr)
}

func run(o Options, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "slack" {
		fmt.Fprintln(stderr, usage())
		return 2
	}
	fs := flag.NewFlagSet("chiron collect slack", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, usage()) }
	doSetup := fs.Bool("setup", false, "")
	check := fs.Bool("check", false, "")
	install := fs.Bool("install-agent", false, "")
	uninstall := fs.Bool("uninstall-agent", false, "")
	cfgPath := fs.String("config", o.ConfigPath, "")
	slackMCP := slackMCPFlag(fs, o)
	ghPath := fs.String("github-token-file", o.GitHubTokenPath, "")
	jiraPath := fs.String("jira-token-file", o.JiraTokenPath, "")
	glPath := fs.String("gitlab-token-file", o.GitLabTokenPath, "")
	bbPath := fs.String("bitbucket-token-file", o.BitbucketTokenPath, "")
	tokenFile := fs.String("slack-token-file", "", "")
	calSetup := fs.Bool("calendar-setup", false, "")
	clientFile := fs.String("google-client-file", "", "")
	calPath := fs.String("calendar-token-file", o.CalendarTokenPath, "")
	if err := fs.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || fs.NArg() > 0 {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "chiron collect slack: %v\n", err)
		return 1
	}
	switch {
	case *doSetup:
		if err := setup(*cfgPath, LocalTarget(o.getenv), stdin, stdout); err != nil {
			return fail(err)
		}
		return 0
	case *calSetup:
		if *clientFile == "" {
			return fail(errors.New(i18n.T("collector.need_client_file")))
		}
		if err := calendarSetup(context.Background(), o, *clientFile, *calPath, stdout); err != nil {
			return fail(err)
		}
		return 0
	case *install:
		var extra []string
		if *cfgPath != o.ConfigPath {
			extra = append(extra, "--config", *cfgPath)
		}
		_, mcpArgs := slackMCP()
		extra = append(extra, mcpArgs...)
		if *tokenFile != "" {
			abs, err := filepath.Abs(*tokenFile)
			if err != nil {
				return fail(err)
			}
			if _, err := readTokenFile(abs); err != nil {
				return fail(err)
			}
			extra = append(extra, "--slack-token-file", abs)
		} else if o.getenv(SlackTokenEnv) != "" {
			// launchd does not pass the shell's environment; the token is not written into the plist either.
			fmt.Fprintln(stdout, i18n.T("collector.env_token_not_passed", SlackTokenEnv))
		}
		if *ghPath != o.GitHubTokenPath {
			extra = append(extra, "--github-token-file", *ghPath)
		}
		if *calPath != o.CalendarTokenPath {
			extra = append(extra, "--calendar-token-file", *calPath)
		}
		if *jiraPath != o.JiraTokenPath {
			extra = append(extra, "--jira-token-file", *jiraPath)
		}
		if *glPath != o.GitLabTokenPath {
			extra = append(extra, "--gitlab-token-file", *glPath)
		}
		if *bbPath != o.BitbucketTokenPath {
			extra = append(extra, "--bitbucket-token-file", *bbPath)
		}
		path, err := installAgent(o.Home, o.Exe, extra, agentEnv(o.getenv), filepath.Join(filepath.Dir(*cfgPath), "collector.log"))
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, i18n.T("collector.installed", path))
		return 0
	case *uninstall:
		path, err := uninstallAgent(o.Home)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, i18n.T("collector.uninstalled", path))
		return 0
	}
	o.GitHubTokenPath = *ghPath
	o.JiraTokenPath = *jiraPath
	o.GitLabTokenPath, o.BitbucketTokenPath = *glPath, *bbPath
	o.CalendarTokenPath = *calPath
	mcpSource, _ := slackMCP()
	src := slackTokenSource{file: *tokenFile, slackMCPSource: mcpSource}
	if *check {
		return checkOnce(o, *cfgPath, src, stdout, stderr)
	}
	return collectOnce(o, *cfgPath, src, stdout, stderr)
}

func (o Options) getenv(key string) string {
	if o.Getenv == nil {
		return os.Getenv(key)
	}
	return o.Getenv(key)
}

// collectOnce runs one collection. Each source runs only with its own token:
// Slack (no token → the Slack part and the CX channels are skipped), the
// calendar (no token file → skipped) and GitHub (public repositories work
// without a token). With no token at all nothing is called.
func collectOnce(o Options, cfgPath string, src slackTokenSource, stdout, stderr io.Writer) int {
	now := o.Now()
	ts := now.Format(time.RFC3339)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s chiron collect slack: %v\n", ts, err)
		return 1
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return fail(err)
	}
	target, err := ValidTarget(cfg.Target)
	if err != nil {
		return fail(err)
	}
	code := 0
	var slack *Slack
	slackToken, slackErr := src.read(o.getenv(SlackTokenEnv))
	switch {
	case slackErr == nil:
		slack = &Slack{Base: o.SlackAPI, token: slackToken}
	case errors.Is(slackErr, ErrNoSlackToken):
	default: // 적어 둔 토큰 파일·환경 변수가 잘못됨: 알리고 나머지는 돈다
		fmt.Fprintf(stderr, "%s chiron collect slack: %v\n", ts, slackErr)
		code = 1
	}
	calendar, calErr := o.calendarClient(o.CalendarTokenPath)
	if calErr != nil {
		fmt.Fprintf(stderr, "%s chiron collect slack: %v\n", ts, calErr)
		code = 1
	}
	ghToken, ghErr := o.codeToken(context.Background(), store.HostGitHub, "")
	if ghErr != nil {
		fmt.Fprintf(stderr, "%s chiron collect slack: %v\n", ts, ghErr)
	}
	_, jiraToken, _ := readJiraToken(o.JiraTokenPath, o.getenv)
	if slack == nil && calendar == nil && ghToken == "" && jiraToken == "" && !o.anyCodeToken() {
		if code != 0 {
			return code
		}
		return fail(errors.New(i18n.T("collector.no_token")))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	chiron := &Chiron{Target: target, token: cfg.Token, Run: store.CollectorRunHourly, CheckAgent: o.checkAgentState()}
	dailyNotify(ctx, o, chiron, cfgPath, stdout, stderr)
	refused := errors.New(i18n.T("collector.token_refused"))
	if slack != nil {
		c, err := collectSlackOnce(ctx, o, chiron, slack, stdout)
		if errors.Is(err, ErrChironToken) {
			return fail(refused)
		}
		if err != nil {
			return fail(err)
		}
		code = max(code, c)
	} else {
		fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", ts, i18n.T("collector.slack_skipped"))
	}
	code = collectCalendarOnce(ctx, o, chiron, calendar, code, stdout, stderr)
	code = collectActivityOnce(ctx, o, chiron, func() string { return ghToken }, false, code, stdout, stderr)
	cx, err := collectCX(ctx, chiron, slack, func(repos []string) *GitHub {
		g := NewGitHub(ghToken, repos)
		g.Base = o.GitHubAPI
		return g
	}, now)
	switch {
	case errors.Is(err, ErrChironToken):
		return fail(refused)
	case err != nil:
		return fail(err)
	case cx.Off:
		return code
	}
	skipped := ""
	if cx.ChannelsSkipped {
		skipped = i18n.T("collector.cx_channels_skipped")
	}
	fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", ts,
		cxDoneLine(cx.Channels, cx.Messages, skipped, cx.Repos, cx.PRs, cx.Failures))
	if cx.Failures > 0 {
		code = 1
	}
	return code
}

// collectSlackOnce runs the waiting '지금 가져오기' requests and the regular
// Slack collection; it returns the exit code of this part.
func collectSlackOnce(ctx context.Context, o Options, chiron *Chiron, slack *Slack, stdout io.Writer) (int, error) {
	now := o.Now()
	// 기다리는 '지금 가져오기' 요청이 있으면 먼저(확인 작업이 없는 설치에서도 1시간 안에 돈다).
	runs, err := runRequests(ctx, chiron, func() (*Slack, error) { return slack, nil }, o.Now)
	logRuns(stdout, now, runs)
	if errors.Is(err, ErrChironToken) {
		return 1, err
	}
	sum, err := collect(ctx, chiron, slack, "c"+now.UTC().Format("20060102T150405"), now, "")
	switch {
	case errors.Is(err, ErrChironOff):
		fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", now.Format(time.RFC3339), i18n.T("collector.slack_off"))
		return 0, nil
	case err != nil:
		return 1, err
	}
	people := ""
	switch {
	case sum.People != nil && sum.PeopleError != "":
		people = i18n.T("collector.people_failed", sum.PeopleError)
	case sum.People != nil:
		people = peopleDoneLine(sum.People.People, sum.People.Counted)
	}
	fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", now.Format(time.RFC3339), slackDoneLine(sum.Targets, sum.Uploaded, sum.Failed, people))
	if sum.Failed > 0 || sum.PeopleError != "" {
		return 1, nil
	}
	return 0, nil
}

// collectCalendarOnce runs the calendar part of one collection and returns
// the exit code so far (1 on a failure; the Slack and CX parts still run).
func collectCalendarOnce(ctx context.Context, o Options, chiron *Chiron, g *Google, code int, stdout, stderr io.Writer) int {
	ts := o.Now().Format(time.RFC3339)
	sum, err := collectCalendar(ctx, chiron, g)
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "%s chiron collect slack: %s: %v\n", ts, i18n.T("collector.calendar"), err)
		return 1
	case sum.Skipped || sum.Off:
		return code
	case sum.Error != "":
		fmt.Fprintf(stderr, "%s chiron collect slack: %s\n", ts, i18n.T("collector.calendar_failed", sum.Error))
		return 1
	}
	fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", ts, calendarDoneLine(sum.Members, sum.Events, sum.Unmatched))
	return code
}
