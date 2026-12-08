// Made from internal/i18n (messages_en.go, messages_ko.go) and the param names in docs/API-ERRORS.md —
// do not edit by hand: change the catalogs, then run
//   CHIRON_UPDATE_WEB_DICT=1 go test ./internal/i18n -run TestWebDict
import { defineDict } from "../define";

export const status = defineDict({
  en: {
    "status.cli_missing": "Claude is not connected, so evidence suggestions, rehearsals and judgment checks are off for now.",
    "status.demo": "The example team does not use AI. With real use, evidence suggestions, rehearsals and feedback drafts are on.",
    "status.gateway_busy": "Claude is busy or reached today's call limit. Try again in a moment (or tomorrow).",
    "status.gateway_not_configured": "The Claude connection is not set up, so evidence suggestions, rehearsals and judgment checks are off for now.",
    "status.gateway_unauthorized": "The Claude connection was refused, so evidence suggestions, rehearsals and judgment checks are off for now.",
    "status.gateway_unreachable": "Could not reach Claude, so evidence suggestions, rehearsals and judgment checks are off for now.",
    "status.not_logged_in": "Claude is not signed in, so evidence suggestions, rehearsals and judgment checks are off for now.",
    "status.rate_limited": "Claude hit its usage limit. Try again in a moment.",
    "status.step_gateway_env": "Set CLAUDE_GATEWAY_URL and WITEMS_INTERNAL_TOKEN in the chiron app container and restart it.",
    "status.step_gateway_running": "On the computer running Witems, check that claude-gateway is running.",
    "status.step_gateway_token": "Check that WITEMS_INTERNAL_TOKEN in the chiron app container matches the gateway, then restart it.",
    "status.step_gateway_url": "Check that CLAUDE_GATEWAY_URL in the chiron app container points to it (for example http://host.docker.internal:4790).",
    "status.step_install": "Install Claude Code: in a terminal, run curl -fsSL https://claude.ai/install.sh | bash",
    "status.step_login": "Finish signing in (/login) as it guides you.",
    "status.step_reload": "Reload this page.",
    "status.step_reload_no_restart": "Reload this page (no need to restart chiron).",
    "status.step_run": "Run claude in a terminal.",
    "status.step_run_login": "Run claude in a terminal and sign in as it guides you.",
    "status.timeout": "Claude took too long to reply and was stopped. Try again in a moment.",
  },
  ko: {
    "status.cli_missing": "Claude 에 연결되지 않아 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.",
    "status.demo": "예시 팀에서는 AI 를 쓰지 않아요. 실제로 쓸 때 근거 후보 뽑기·연습·피드백 초안이 켜져요.",
    "status.gateway_busy": "Claude 가 지금 바쁘거나 오늘 호출 한도에 닿았어요. 잠시 뒤(또는 내일) 다시 시도해 주세요.",
    "status.gateway_not_configured": "Claude 연결이 설정되지 않아 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.",
    "status.gateway_unauthorized": "Claude 연결이 거절되어 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.",
    "status.gateway_unreachable": "Claude 에 연결하지 못해 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.",
    "status.not_logged_in": "Claude 에 로그인되어 있지 않아 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.",
    "status.rate_limited": "Claude 사용 한도에 걸렸어요. 잠시 뒤 다시 시도해 주세요.",
    "status.step_gateway_env": "chiron 앱 컨테이너에 CLAUDE_GATEWAY_URL 과 WITEMS_INTERNAL_TOKEN 을 넣고 다시 띄웁니다.",
    "status.step_gateway_running": "Witems 를 띄운 컴퓨터에서 claude-gateway 가 실행 중인지 확인합니다.",
    "status.step_gateway_token": "chiron 앱 컨테이너의 WITEMS_INTERNAL_TOKEN 이 게이트웨이와 같은지 확인하고 다시 띄웁니다.",
    "status.step_gateway_url": "chiron 앱 컨테이너의 CLAUDE_GATEWAY_URL 이 그 주소(예: http://host.docker.internal:4790)를 가리키는지 확인합니다.",
    "status.step_install": "Claude Code를 설치합니다: 터미널에서 curl -fsSL https://claude.ai/install.sh | bash",
    "status.step_login": "안내에 따라 로그인(/login)을 마칩니다.",
    "status.step_reload": "이 화면을 새로고침합니다.",
    "status.step_reload_no_restart": "이 화면을 새로고침합니다(chiron 을 다시 켤 필요는 없습니다).",
    "status.step_run": "터미널에서 claude 를 실행합니다.",
    "status.step_run_login": "터미널에서 claude 를 실행하고 안내에 따라 로그인합니다.",
    "status.timeout": "Claude 응답이 너무 오래 걸려 멈췄어요. 잠시 뒤 다시 시도해 주세요.",
  },
});
