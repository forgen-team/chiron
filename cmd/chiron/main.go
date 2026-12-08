// Command chiron runs the team-lead tool: a local web server on 127.0.0.1
// with the UI embedded, SQLite storage and AI calls through the locally
// installed Claude Code CLI. CHIRON_MODE=witems runs it as a Witems app
// container instead — only in binaries built with -tags witems
// (witems_on.go); the public build refuses that mode at start-up (witems_off.go).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/claudecli"
	"github.com/forgen-team/chiron/internal/clicore"
	"github.com/forgen-team/chiron/internal/collector"
	"github.com/forgen-team/chiron/internal/config"
	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/demo"
	"github.com/forgen-team/chiron/internal/feedbackdraft"
	httpapi "github.com/forgen-team/chiron/internal/http"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/judgecheck"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/rehearse"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/internal/webui"
	"github.com/forgen-team/chiron/migrations"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "collect" {
		// `chiron collect slack …`: the Mac Slack collector (internal/collector), not the server.
		os.Exit(collector.Main(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	cfg, showVersion, err := parseArgs(os.Args[1:], config.Load(), os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		os.Exit(2)
	}
	if showVersion {
		fmt.Printf("chiron %s\npart of the forgen family — https://github.com/forgen-team/forgen\n", version)
		return
	}
	if err := run(cfg); err != nil {
		log.Fatalf("chiron: %v", err)
	}
}

// parseArgs reads the command line over the env defaults. --demo is the 예시 팀: it has its
// own throwaway data folder and port, so combining it with --data-dir (or the Witems app
// mode) is refused rather than guessed — an example team must never reach a real data folder.
func parseArgs(args []string, cfg config.Config, out io.Writer) (config.Config, bool, error) {
	fs := flag.NewFlagSet("chiron", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		fmt.Fprintln(out, i18n.T("cli.usage", config.DefaultPort))
		fs.PrintDefaults()
	}
	showVersion := fs.Bool("version", false, i18n.T("cli.flag_version"))
	fs.IntVar(&cfg.Port, "port", cfg.Port, i18n.T("cli.flag_port", config.DefaultPort))
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, i18n.T("cli.flag_data_dir"))
	noBrowser := fs.Bool("no-browser", false, i18n.T("cli.flag_no_browser"))
	fs.BoolVar(&cfg.Demo, "demo", false, i18n.T("cli.flag_demo", config.DemoPort))
	if err := fs.Parse(args); err != nil {
		return cfg, false, err
	}
	if fs.NArg() == 1 && fs.Arg(0) == "help" {
		fs.Usage()
		return cfg, false, flag.ErrHelp
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return cfg, false, errors.New("unexpected arguments")
	}
	if *noBrowser {
		cfg.OpenBrowser = false
	}
	if cfg.Demo {
		explicitDir := false
		fs.Visit(func(f *flag.Flag) { explicitDir = explicitDir || f.Name == "data-dir" })
		if explicitDir || cfg.Witems.Enabled {
			fmt.Fprintln(out, i18n.T("cli.demo_conflict"))
			return cfg, false, errors.New("--demo conflicts with --data-dir or the Witems mode")
		}
	}
	return cfg, *showVersion, nil
}

func run(cfg config.Config) error {
	app := cfg.Witems
	if app.Enabled {
		if err := witemsBuilt(); err != nil {
			return err
		}
		if err := app.Validate(); err != nil {
			return err
		}
		cfg.OpenBrowser = false
	}
	ln, existing, err := listenFor(cfg)
	if err != nil {
		return err
	}
	if existing != "" {
		fmt.Println(i18n.T("cli.already_running", existing))
		if cfg.OpenBrowser {
			openBrowser(existing)
		}
		return nil
	}
	ctx := context.Background()
	if cfg.Demo {
		// The example team lives in a throwaway folder of its own and goes away with the process.
		dir, err := os.MkdirTemp("", "chiron-demo-")
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("demo data folder: %w", err)
		}
		cfg.DataDir = dir
		defer func() { _ = os.RemoveAll(dir) }()
	}
	dbPath := filepath.Join(cfg.DataDir, "chiron.db")
	st, err := openStore(ctx, dbPath)
	if err != nil {
		_ = ln.Close()
		return err
	}
	defer st.Close()
	if cfg.Demo {
		if err := demo.Seed(ctx, st, time.Now()); err != nil {
			_ = ln.Close()
			return err
		}
	}

	deps, status, auto := buildDeps(cfg, st)
	if deps.LocalFrames = localFramesAllowed(cfg, ln.Addr(), os.Getenv); deps.LocalFrames {
		log.Printf("dev harness: pages on localhost may frame this example team (%s=1)", envDevFrames)
	}
	daily, stopDaily := context.WithCancel(ctx)
	defer stopDaily()
	go st.RunDaily(daily, func(err error) { log.Printf("daily: %v", err) })
	if deps.Slack != nil && deps.Slack.Flow != nil {
		// 수집기가 올린 슬랙 메시지의 후보 뽑기는 서버 수명 안에서 돈다(읽기는 맥 수집기가 함).
		deps.Slack.Flow.Base = daily
	}
	if auto != nil {
		// 슬랙 근거 자동 반영 + 성향 다시 계산: 쌓여 있던 검토 전 후보를 먼저 넣고, 초안보다 새 근거가 있는 팀원을 다시 계산한다.
		go auto.run(daily)
	}
	srv := &http.Server{
		Handler:           httpapi.NewRouter(deps),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return serve(ctx, cfg, srv, ln, status, dbPath)
}

// openStore opens the database and applies the migrations.
func openStore(ctx context.Context, dbPath string) (*store.SQLiteStore, error) {
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("migrations: %w", err)
	}
	// 지난 실행이 보내는 도중 끝났으면(강제 종료 등) 그 전송 기록은 pending 으로 남아 있다 — "결과 모름(중단됨)"으로 바꾼다.
	n, err := st.InterruptPendingAICalls(ctx)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	if n > 0 {
		log.Printf("ai calls: %d send(s) interrupted by the last stop (may have been sent, result unknown)", n)
	}
	// 이미 받아 둔 슬랙 사람 목록도 가명 사전에 맞춘다(다음 수집을 기다리지 않음). 실패해도 열기는 계속한다.
	if err := st.SyncSlackPseudonyms(ctx); err != nil {
		log.Printf("pseudonyms: sync slack people: %v", err)
	}
	return st, nil
}

// buildDeps wires the API: the Witems guard and app files in the app mode,
// the embedded UI in the standalone app.
func buildDeps(cfg config.Config, st *store.SQLiteStore) (httpapi.RouterDependencies, handlers.ClaudeStatusSource, *autoDraft) {
	status, gen := newAI(cfg)
	sender := aisend.New(gen, st, st)
	flow := &meetings.Service{Store: st, Sender: sender}
	portraits := &portrait.Service{Store: st, Sender: sender, AIReady: aiReady(status)}
	deps := httpapi.RouterDependencies{Store: st, Team: st, Work: st, State: st, Claude: status, AppVersion: version, DataDir: cfg.DataDir, Demo: cfg.Demo,
		Meetings:       &httpapi.MeetingDependencies{Store: st, Pseudonyms: st, Flow: flow},
		Data:           &httpapi.DataDependencies{Signals: st, Data: st, Migrations: migrations.Files},
		Rehearsals:     &httpapi.RehearsalDependencies{Store: st, Flow: &rehearse.Service{Store: st, Sender: sender}},
		Judgment:       &httpapi.JudgmentDependencies{Store: st, Flow: &judgecheck.Service{Store: st, Sender: sender}},
		FeedbackDrafts: &httpapi.FeedbackDraftDependencies{Flow: &feedbackdraft.Service{Store: st, Sender: sender, AIReady: aiReady(status)}},
		Portraits:      &httpapi.PortraitDependencies{Flow: portraits},
		Promises:       &httpapi.PromiseDependencies{Store: st},
		Growth:         &httpapi.GrowthDependencies{Store: st}}
	deps.Week = &httpapi.WeekDependencies{Store: st}
	// 맥 알림(v5 ⑦): 연결 화면의 스위치와, 수집기가 09:00 에 받아 가는 하루 요약(수만, 이름 없음).
	deps.Notify = &httpapi.NotifyDependencies{Store: st, Tokens: st}
	if app := cfg.Witems; app.Enabled {
		wireWitems(&deps, app, st)
	} else {
		deps.UI = webui.Handler()
	}

	// 슬랙: 맥 수집기가 읽어 올린다(단독판은 127.0.0.1 로). 후보 뽑기만 aisend(가명 처리)를 거친다.
	slackFlow := &slackpull.Service{Store: st, Sender: sender}
	if !cfg.Witems.Enabled && !cfg.Demo && runtime.GOOS == "darwin" {
		// 단독판: 서버와 수집기가 같은 맥 — '지금 가져오기' 요청 뒤 수집기의 짧은 확인 작업을 바로 깨운다.
		// 서버는 슬랙 토큰을 모르고 슬랙을 부르지 않는다(수집기만 읽음). 작업이 없으면 다음 확인을 기다린다.
		slackFlow.Kick = func() {
			go func() {
				if err := collector.KickCheck(); err != nil {
					log.Printf("slack fetch: collector check job not started (installed? chiron collect slack --install-agent): %v", err)
				}
			}()
		}
	}
	deps.Slack = &httpapi.SlackDependencies{Store: st, Tokens: st, Flow: slackFlow}
	auto := newAutoDraft(cfg, st, portraits, slackFlow, &deps)
	// CX 피드백(016): 같은 맥 수집기가 지정 채널 글·지정 저장소 PR 을 올린다. 기능 후보만 aisend(가명 처리)를 거친다.
	deps.CX = &httpapi.CXDependencies{Store: st, Tokens: st, Flow: &cxfeedback.Service{Store: st, Sender: sender}}
	// 캘린더 연결(019): 같은 맥 수집기가 1:1 일정 메타데이터만 올린다(구글 토큰은 수집기 쪽에만). AI 는 쓰지 않는다.
	deps.Calendar = &httpapi.CalendarDependencies{Store: st, Tokens: st}
	// GitHub·Jira 활동과 되긁기(024): 같은 맥 수집기가 PR·리뷰·이슈 메타데이터만 올린다(토큰은 수집기 쪽에만). AI 는 쓰지 않는다.
	deps.Activity = &httpapi.ActivityDependencies{Store: st, Tokens: st, Kick: slackFlow.Kick}
	return deps, status, auto
}

// serve runs srv until SIGINT/SIGTERM or a server error, then shuts down.
func serve(ctx context.Context, cfg config.Config, srv *http.Server, ln net.Listener, status handlers.ClaudeStatusSource, dbPath string) error {
	// Register before serving: startup below can take seconds (the Claude
	// check), and a signal arriving then must still shut down cleanly.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	announce(ctx, cfg, status, ln.Addr().String(), dbPath)
	select {
	case <-stop:
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("server: %w", err)
		}
	}
	fmt.Println(i18n.T("cli.shutting_down"))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	return nil
}

// announce reports the AI backend and where the app runs, and opens the browser.
func announce(ctx context.Context, cfg config.Config, status handlers.ClaudeStatusSource, addr, dbPath string) {
	url := "http://" + addr
	if cfg.Demo {
		fmt.Printf("\n%s\n\n", i18n.T("cli.demo_running", url, dbPath))
		if cfg.OpenBrowser {
			openBrowser(url)
		}
		return
	}
	reportAI(ctx, status)
	if cfg.Witems.Enabled {
		log.Printf("chiron %s (Witems app) listening on %s, data %s", version, addr, dbPath)
	} else {
		fmt.Printf("\n%s\n\n", i18n.T("cli.running", url, dbPath))
	}
	if cfg.OpenBrowser {
		openBrowser(url)
	}
}

// newAI builds the AI backend's status source and its generation client: the
// host claude-gateway in the Witems app mode, else the local claude CLI. The
// client goes only to aisend.New — the single send entry point behind the
// pseudonym check (design S3-2) — so nothing else can call the model. No AI
// call reads Slack (the Mac collector does).
func newAI(cfg config.Config) (handlers.ClaudeStatusSource, aisend.Generator) {
	if cfg.Demo {
		// No claude CLI, no gateway, and not the test-only fake AI either (it answers with made-up
		// quotes): every AI call of the example team stops with "예시 팀에서는 AI 를 쓰지 않아요".
		return demoAI{}, demoAI{}
	}
	if cfg.Witems.Enabled {
		// App "" → WITEMS_APP_NAME, else "chiron" (X-Witems-App picks the gateway's account profile).
		gw := &llm.ClaudeGatewayClient{BaseURL: cfg.Witems.GatewayURL, InternalToken: cfg.Witems.InternalToken}
		return witemsStatus(gw), withFake(gw)
	}
	gate := clicore.NewGate(clicore.GateConfig{Concurrency: cfg.Concurrency, DailyLimit: cfg.DailyCallLimit})
	cli := claudecli.New(claudecli.Config{Bin: cfg.ClaudeBin, TempBase: filepath.Join(cfg.DataDir, "tmp"), Gate: gate, DefaultModel: cfg.Model})
	return cli, withFake(cli)
}

func reportAI(ctx context.Context, status handlers.ClaudeStatusSource) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	st := status.Status(ctx)
	switch {
	case st.Ready:
		fmt.Println(i18n.T("cli.claude_ready", st.Version))
	case st.Code == claudecli.CodeCLIMissing:
		fmt.Println(i18n.T("cli.claude_missing"))
	case st.Code == claudecli.CodeNotLoggedIn:
		fmt.Println(i18n.T("cli.claude_not_logged_in"))
	default:
		fmt.Println(i18n.T("cli.claude_status", st.Code))
	}
}

// listenFor binds the Witems app address as given (inside a container), or
// the standalone loopback port.
func listenFor(cfg config.Config) (net.Listener, string, error) {
	if cfg.Demo {
		return listenDemo(cfg.Port)
	}
	if !cfg.Witems.Enabled {
		return listen(cfg.Port)
	}
	ln, err := net.Listen("tcp", cfg.Witems.Addr)
	if err != nil {
		return nil, "", fmt.Errorf("listen %s: %w", cfg.Witems.Addr, err)
	}
	return ln, "", nil
}

// listen binds 127.0.0.1 on the requested port (default config.DefaultPort).
// When the port is taken by another running chiron its URL is returned so the
// caller can just open it; when taken by something else (and the port was not
// given explicitly) a free port is used instead.
func listen(port int) (net.Listener, string, error) {
	explicit := port != 0
	if port == 0 {
		port = config.DefaultPort
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, "", nil
	}
	if url := "http://" + addr; isChiron(url) {
		return nil, url, nil
	}
	if explicit {
		return nil, "", fmt.Errorf("%s: %w", i18n.T("cli.port_unavailable", port), err)
	}
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("listen: %w", err)
	}
	return ln, "", nil
}

// listenDemo binds the 예시 모드's port: config.DemoPort, or the one given (then it must be free).
// Unlike listen it never hands back a running chiron — a demo must not open someone's real data.
func listenDemo(port int) (net.Listener, string, error) {
	explicit := port != 0
	if !explicit {
		port = config.DemoPort
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil {
		return ln, "", nil
	}
	if explicit {
		return nil, "", fmt.Errorf("%s: %w", i18n.T("cli.port_unavailable", port), err)
	}
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("listen: %w", err)
	}
	return ln, "", nil
}

func isChiron(url string) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url + "/v1/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		Service string `json:"service"`
	}
	return json.NewDecoder(resp.Body).Decode(&body) == nil && body.Service == handlers.ServiceName
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Print(i18n.T("cli.browser_failed", err, url))
		return
	}
	go func() { _ = cmd.Wait() }()
}

// envDevFrames lets a screen-measuring harness on this machine put the app in
// an iframe (phone widths below the browser's minimum window width).
const envDevFrames = "CHIRON_DEV_FRAME_ANCESTORS"

// localFramesAllowed: only when the variable is exactly "1", only chiron --demo
// (throwaway data) in the standalone app, and only while the server is bound
// to a loopback address. Real data, the Witems app mode and any other bind
// address keep framing refused (X-Frame-Options DENY).
func localFramesAllowed(cfg config.Config, bound net.Addr, getenv func(string) string) bool {
	if getenv(envDevFrames) != "1" || !cfg.Demo || cfg.Witems.Enabled {
		return false
	}
	tcp, ok := bound.(*net.TCPAddr)
	return ok && tcp.IP.IsLoopback()
}

// aiReady is the AI backend's "usable now" (the status the screens show): the
// feedback draft asks it before sending so a draft with AI off sends nothing.
func aiReady(status handlers.ClaudeStatusSource) func(context.Context) bool {
	return func(ctx context.Context) bool { return status.Status(ctx).Ready }
}
