# chiron

면담과 관찰로 팀원별 근거를 쌓아 팀원을 이해하고, 다음 1:1 을 준비하고, 대화가 필요한 때를 알려 주는 **팀장 혼자 쓰는 도구**입니다. 근거만으로 만든 팀원 에이전트와 대화를 미리 연습하고, 일 종류별 속도로 배분 범위도 볼 수 있습니다. 팀원은 가입하지도 입력하지도 않습니다.

![이번 주: 누구와 대화가 필요한지, 근거와 다음 행동](docs/screenshots/this-week.ko.png)

![팀원의 '사람' 탭: 확신도가 붙은 성향, 요즘 변화와 그 이유·원문](docs/screenshots/person.ko.png)

(스크린샷은 내장 예시 팀(`chiron --demo`)입니다. 지어낸 사람이고 실제 데이터가 아닙니다.)

- 구조(영어): [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
- 쓰임 원칙: [USE-POLICY.ko.md](USE-POLICY.ko.md) — 인사 평가·징계·보상·채용 결정에 쓰지 않습니다.
- 호스트 앱 모드(선택): [docs/HOST-MODE.md](docs/HOST-MODE.md)

## 요구 사항

| 무엇 | 버전 | 쓰임 |
|---|---|---|
| Go | 1.26 이상(`go.mod`) | 서버 빌드 |
| Node.js·npm | 22(CI 와 같음) | 화면 빌드 |
| macOS | 단독판의 기본 대상 — `make build` 가 universal 바이너리를 만듭니다(리눅스는 `make linux`) | 내 컴퓨터에서 실행 |
| Claude Code CLI(`claude`) | 터미널에서 `claude` 를 한 번 실행해 로그인 | AI 가 필요한 곳(면담 기록에서 근거 후보 뽑기·연습·피드백 초안)에만. 없어도 나머지 화면과 `chiron --demo` 는 그대로 됩니다 |
| 디자인 패키지 `@forgen-team/*` | `web/vendor/` 에 들어 있음 | 화면 빌드 — 레지스트리 토큰 불필요 |

## 빠른 시작 (3단계)

```bash
# 1. 받기
git clone https://github.com/forgen-team/chiron.git && cd chiron

# 2. 빌드 (화면 + 서버 → dist/chiron)
make build

# 3. 예시 팀으로 둘러보기 (임시 데이터, AI·슬랙 수집 없음, 끝내면 사라짐)
dist/chiron --demo
```

`--demo` 는 지어낸 팀원 4명이 든 예시 팀을 엽니다 — 준비 중인 1:1, 기록한 1:1, 후보 확인을 기다리는 1:1 이 하나씩, 승인된 근거(성향 6축 모두 강점·주의할 점), 상태 체크, 연습 1개, 일 기록 몇 개. 임시 데이터 폴더에서 돌아서 **내 실제 데이터를 읽지도 바꾸지도 않고**, AI 를 부르지 않고, 슬랙·GitHub·캘린더도 가져오지 않습니다. Ctrl+C 로 끝내면 사라집니다. 화면 맨 위에 "예시 팀" 표시가 한 줄 뜹니다.

**실제로 쓰기**: `claude` 로 로그인해 둔 뒤 `dist/chiron` 을 실행합니다(브라우저가 열립니다). 팀원을 추가하고, 면담 뒤 자유 메모를 남기면 가명 처리 → AI 가 근거 후보를 내고 → 내가 승인한 것만 근거가 됩니다. 데이터는 이 컴퓨터(`~/Library/Application Support/Chiron/chiron.db`)에만 있고, Claude 로는 가명 처리한 글만 갑니다.

## 할 수 있는 것

| 어디 | 내용 |
|---|---|
| 이번 주 | 대화가 필요한 사람(근거와 다음 행동), 기록 안 한 1:1, 내가 챙길 약속 |
| 1:1 | 팀원별 다음 1:1. 열어서 준비(빈 축·흔들리는 축을 채울 질문과 관찰 과제, 이유와 함께)하고, 진행하고, 기록합니다 |
| 약속 | 1:1 에서 정한 약속. Jira 이슈나 PR 에 이어 둔 것은 그 상태를 따라갑니다 |
| 연결 | 슬랙·구글 캘린더·코드 호스트(GitHub·GitLab·Bitbucket)·Jira 켜기, 수집기 연결 토큰 만들기, 읽는 범위 정하기 — 아래 [슬랙 가져오기](#슬랙-가져오기-맥-수집기)·[코드 호스트와 Jira](#코드-호스트와-jira-맥-수집기) 등 |
| 팀원(팀 목록에서) | 탭 5개: **사람**(성향 6축의 근거·확신도(라벨·점수 없음), 대하는 법, 다음에 해볼 것), **1:1**, **활동**(지난 30일, 연결한 곳에서 읽음), **약속**, **성장 기록**(이번 분기 목표와 근거, Markdown 으로 복사) |
| 면담 기록 | 기록 → 가명 처리 → AI 근거 후보 → 승인한 것만 근거 |
| 연습 | 승인된 근거로만 만든 팀원 에이전트와 리허설(내 예측 먼저), 결과 기록, 적중률(D1) |
| 배분 | **개발 직군만**(팀원 정보의 직군이 '개발'인 사람 — 디자인·기획·CX·미정은 아직 대상이 아님). 일 기록(PR 링크 선택)·방해 요인·가용 시간·공휴일, 한 일 또는 여러 일 묶음 배분안(A/B) 50%/90% 범위, 추정 점검(D2). 순위·추천 없음 |

## 설치·실행 (맥 단독판)

AI 기능을 켜기 전에 [USE-POLICY.ko.md](USE-POLICY.ko.md) 의 'AI 공급자(Anthropic)로 가는 것'을 읽으세요.

맥(Apple 실리콘·Intel):

```bash
brew install forgen-team/tap/chiron
```

Homebrew 없이는 [릴리스](https://github.com/forgen-team/chiron/releases)에서 `chiron-v<버전>-darwin-arm64.tar.gz`(Apple 실리콘) 또는 `chiron-v<버전>-darwin-amd64.tar.gz`(Intel)를 받아 풀고 `chiron` 을 PATH 에 있는 폴더에 둡니다. 소스에서 빌드하는 길은 위 [빠른 시작](#빠른-시작-3단계)입니다.

바이너리는 Apple 서명·공증을 받지 않았습니다. brew cask 는 설치할 때 macOS 격리 표시(quarantine)를 지우므로(설치 메시지에 알림) 바로 실행됩니다. 브라우저로 받은 tar.gz 만 첫 실행이 막히니 둘 중 하나로 한 번 허용합니다: 푼 파일에 `xattr -d com.apple.quarantine ./chiron` 를 실행하거나, 한 번 실행해 막힌 뒤 시스템 설정 → 개인정보 보호 및 보안 → 보안 에서 `chiron` 옆 **그래도 열기** 를 누르고 다시 실행합니다.

```bash
chiron                 # 127.0.0.1:4720 에서 실행하고 브라우저를 엽니다(이미 켜져 있으면 그 화면을 엽니다)
chiron --no-browser    # 브라우저를 열지 않음
chiron --port 4730     # 포트 지정(0 = 4720, 사용 중이면 빈 포트)
chiron --data-dir DIR  # 데이터 폴더 지정
chiron --demo          # 예시 팀(임시 데이터 폴더, 포트 4721 또는 빈 포트). --data-dir 와는 함께 쓸 수 없음
chiron --version
```

소스에서 빌드하면 실행 파일은 `dist/chiron` 이고 PATH 에는 없습니다. 이 문서에서 `chiron` 으로 시작하는 명령(아래 `chiron collect slack ...` 포함)은 `./dist/chiron` 으로 바꿔 쓰거나, 한 번 PATH 에 복사해 두세요(예: `mkdir -p ~/.local/bin && cp dist/chiron ~/.local/bin/` 하고 `~/.local/bin` 을 `PATH` 에 추가). `--install-agent` 는 남겨 둘 복사본에서 실행하세요 — launchd 가 실행 파일의 절대 경로를 기록합니다.

- 데이터: `~/Library/Application Support/Chiron/chiron.db`(SQLite, 파일 권한 0600, 폴더 0700). 이 컴퓨터 밖으로 동기화하지 않습니다.
- 언어: 영어 또는 한국어. 웹 화면·CLI·서버가 만드는 글(신호·요약·기본 성향·질문 은행)·API 오류 문구는 `CHIRON_LANG` → 로캘(`LC_ALL` → `LC_MESSAGES` → `LANG`) → 영어 순으로 정하고, `ko` 로 시작하면 한국어입니다. AI 가 쓰는 글의 언어는 `CHIRON_AI_LANG`, 없으면 같은 규칙을 따릅니다(기록 원문 인용은 번역하지 않음). 한국어 맥이면 따로 설정하지 않아도 한국어입니다. `--install-agent` 는 설치할 때 같은 규칙으로 정한 값을 launchd 작업에 적습니다(launchd 는 셸의 `LANG` 을 물려받지 않음). Witems 이미지는 `CHIRON_LANG=ko`. API 오류의 안정된 키는 [docs/API-ERRORS.md](docs/API-ERRORS.md).
- 이 컴퓨터의 브라우저에서만 열립니다(127.0.0.1, 다른 Host·Origin·교차 사이트 요청 거부, 화면 iframe 삽입 금지).
- 종료: 실행한 터미널에서 Ctrl+C.

## AI (Claude)

근거 후보 추출·리허설·슬랙 가져오기에 쓰고, 나머지 화면은 AI 없이 동작합니다.

- 단독판은 이 맥에 설치·로그인된 **Claude Code CLI**(`claude`, 개인 구독)를 부릅니다. 없거나 로그인 전이면 화면에 고치는 방법이 나옵니다.
- 보내는 글은 모두 한 진입점(`internal/aisend`)을 지납니다: 가명 처리(가명 사전 + 이메일·전화·핸들 등 자동 제거) → 최종 본문 검사 → **사전에 없는 이름 후보가 있으면 보내지 않고 보류** → 전송 기록(가명본만). 팀원 이름과 입력한 별칭은 가명 사전에 자동으로 들어갑니다. 보류가 찾는 이름 후보는 호칭이 붙은 한글 이름(민수 님, 민수 씨), 호칭이 붙은 영문 이름, 대문자로 시작하는 영문 이름+성(Jane Doe)이에요. 대문자로 시작하는 한 낱말("Morgan")은 이름으로 보지 않으니, 팀 밖 사람의 이름은 가명 사전에 직접 넣어 두세요.
- AI 는 후보만 냅니다. 텍스트에서 감정을 자동 판정하지 않고, 승인한 것만 근거가 됩니다.

## 슬랙 가져오기 (맥 수집기)

내 맥에서 도는 **수집기**(`chiron collect slack`)가 내 슬랙 계정으로 **내가 들어가 있는 채널에서 그 팀원이 쓴 메시지**를 주기적으로 읽어 chiron 에 올리고, chiron 이 가명 처리한 뒤 근거 후보로 만듭니다. 단독판(`http://127.0.0.1:4720`)과 Witems(`https://witems.example.com/apps-api/chiron`)가 같은 방식입니다.

- AI 는 슬랙을 읽지 않습니다. 수집기는 정해진 코드가 Slack 읽기 API 중 `search.messages`·`users.info`·`users.list`·`auth.test` 만 부릅니다(CX 채널을 지정했으면 그 채널만 `conversations.history` 도 — 아래 '밖으로 나가는 것')(그 밖의 메서드는 코드에서 거부).
- DM·그룹 DM·봇 글은 수집기가 버리고, 서버도 채널 ID(D…)로 한 번 더 거릅니다.
- 슬랙 토큰은 **맥에만** 둡니다 — chiron 서버로 보내거나 저장하지 않고, 로그·오류에도 남기지 않습니다. 수집기는 아래 순서로 찾고 **읽기만** 합니다.
  1. `--slack-token-file 경로`: 슬랙 사용자 토큰(`xoxp-…`) 한 줄만 든 파일. `chmod 600` 이 아니면(다른 사용자가 읽을 수 있으면) 거부합니다.
  2. 환경 변수 `CHIRON_SLACK_TOKEN`: 한 번 돌릴 때용 — launchd 주기 작업에는 넘어가지 않습니다(토큰을 plist 에 쓰지 않음).
  필요한 범위: `search:read`·`users:read`(이메일로 찾으려면 `users:read.email`).
- **팀원 추가용 슬랙 사용자 목록**: 연결 › 슬랙 가져오기의 **"슬랙 사람 목록·호출 횟수"** 스위치(팀원 글 가져오기와 따로, 기본 꺼짐 — 팀원 추가 패널에서도 한 번 켜자고 안내)를 켜면 수집기가 하루 한 번 워크스페이스 사람 목록(봇·삭제·게스트·나 제외, 이름·표시명·직함·사진·이메일)과 최근 90일 서로 부른(@멘션) 횟수를 올립니다. 횟수는 수집기 메모리에서만 세고 **본문은 올리지 않습니다**. 팀원 추가 패널의 '슬랙 사용자 검색'과 '자주 주고받은 사람' 추천에 쓰이고, 숫자는 그 추천 목록에서만 보입니다. 스위치를 끄면 받아 둔 목록·횟수를 지웁니다.

**슬랙 사용자 토큰(`xoxp-…`) 만들기** — 한 번만, 슬랙의 앱 설정에서:

1. [api.slack.com/apps](https://api.slack.com/apps) 를 열고 **Create New App** → **From scratch**. 이름(예: `chiron`)을 정하고 워크스페이스를 고릅니다.
2. **OAuth & Permissions** → **Scopes** → **User Token Scopes**(Bot Token Scopes 가 아님) → **Add an OAuth Scope**: `search:read`·`users:read`, 이메일로 사람을 찾으려면 `users:read.email` 도.
3. 같은 화면 **OAuth Tokens** 에서 **Install to** 내 워크스페이스를 눌러 허용합니다. 워크스페이스가 승인을 요구하면 관리자에게 요청하세요.
4. **User OAuth Token**(`xoxp-` 로 시작)을 복사합니다. 슬랙에서 나로 행동하는 토큰이니 혼자만 가지세요: `~/.chiron-slack-token` 같은 파일에 토큰만 적고 `chmod 600` 을 하세요.

**가져오기 켜기:**

1. 팀원 추가·정보 고치기 맨 위 '슬랙 사용자 검색'에서 고르거나(사용자 목록을 받은 뒤), '슬랙 사용자 ID'(`U…` — 슬랙 프로필 › ⋮ › 멤버 ID 복사)를 직접 적습니다. 비어 있거나 예전에 적은 표시 이름이면 가져오지 않습니다(이름으로 찾으면 다른 사람 글이 섞일 수 있어 ID 로만 찾고, 작성자 ID 를 수집기와 서버가 다시 확인).
2. 연결 › 슬랙 가져오기에서 켭니다(기본 주기 24시간, 최근 7일, 하루 후보 뽑기 20번). 처음 켤 때 안내를 확인합니다.
3. 같은 화면에서 '수집기 연결 토큰 만들기' — 토큰은 한 번만 보입니다(서버에는 해시만 저장, 폐기 가능).
4. 맥에서 `chiron collect slack --setup` 으로 주소와 토큰을 붙여 넣고(`~/Library/Application Support/Chiron/collector.json`, 0600), `chiron collect slack --install-agent` 로 launchd 작업 두 개를 설치합니다 — 1시간마다 수집, 5분마다 '지금 가져오기' 요청 확인(확인은 chiron 에만 묻고 요청이 없으면 슬랙을 부르지 않음. 단독판은 요청하면 바로 깨움)(`--uninstall-agent` 로 제거, 한 번만은 `chiron collect slack`). 토큰 파일을 쓰면 `chiron collect slack --install-agent --slack-token-file ~/.chiron-slack-token` 처럼 함께 줍니다.
5. 가져온 메시지에 가명 사전에 없는 이름이 있으면 후보 뽑기가 보류됩니다 — 보류 안내에서 이름을 가명 사전에 등록하고 '다시 뽑기'.

알아 둘 것: 슬랙 원문도 다른 기록과 같이 **가명 처리를 거친 뒤에만** Claude 로 갑니다. 슬랙 근거는 '말'(G2 이하)로만 셉니다. 수집기가 읽지 못하면 마지막 수집 결과에 이유가 보입니다.

## 캘린더 연결 (연결 › 캘린더, 맥 수집기)

구글 캘린더의 **1:1 일정**(사람 참석자 2명 = 나 + 팀원)을 같은 맥 수집기가 읽어, 그 팀원의 준비 중 면담에 날짜를 채우거나 새로 만들고, 일정 하루 전 오늘 '다가오는 면담'에, 끝났는데 기록이 없으면 '기록 안 한 면담'에 보입니다. 사람이 이미 다른 날을 정해 뒀으면 그 날을 지키고 표시만 합니다.

- 읽기 전용 범위 `calendar.events.readonly` 하나, `events.list` 한 경로만 부르고, 응답도 id·시작·끝·참석자 이메일만 받습니다. 일정 제목·설명·장소는 받지도 저장하지도 않습니다(chiron 에는 일정 id·시작·끝·상대 팀원만).
- 구글 토큰은 **맥에만**(데이터 폴더 `google-calendar.json`, 0600) — chiron 서버에는 보내지 않습니다.
- **슬랙 없이 캘린더만** 써도 됩니다: 수집기는 토큰마다 따로 돌아, 슬랙 토큰이 없으면 슬랙(과 CX 채널)은 건너뛰고 캘린더만 읽습니다. 매칭은 팀원 '캘린더 이메일'로 합니다(슬랙 사람 목록이 없으므로).

0. 수집기 연결: 연결 › 슬랙 가져오기 › '수집기 연결 토큰 만들기' → 맥에서 `chiron collect slack --setup`(주소·연결 토큰만, 슬랙 토큰은 필요 없음).
1. 구글 클라우드 콘솔에서 프로젝트를 만들고 Google Calendar API 를 사용 설정합니다.
2. OAuth 동의 화면: 사용자 유형 내부(또는 테스트 사용자에 내 계정), 범위 `.../auth/calendar.events.readonly` 하나.
3. 사용자 인증 정보 › OAuth 클라이언트 ID › 애플리케이션 유형 **데스크톱 앱** → JSON 을 내려받습니다.
4. 맥에서 동의 한 번(브라우저가 열리고 이 컴퓨터 127.0.0.1 로 돌아옴, PKCE):
   ```bash
   chiron collect slack --calendar-setup --google-client-file ~/Downloads/client_secret_….json
   ```
5. 연결 › 캘린더에서 켭니다. 수집기 주기 작업(`chiron collect slack --install-agent`, 이미 설치했으면 그대로)이 1시간마다 지난 7일~앞으로 14일의 1:1 을 읽습니다. 토큰 파일을 다른 곳에 두면 `--calendar-token-file 경로` 를 함께 줍니다.
6. 팀원 정보 고치기 › '캘린더 이메일'(비우면 슬랙 프로필 이메일로 맞춤). 연결 화면에 연결 상태·마지막 동기화·매칭 안 된 1:1 수가 보입니다.
7. 그만 쓰려면 스위치를 끄고(받은 일정 삭제) 토큰 파일을 지운 뒤, 구글 계정 › 보안 › 서드 파티 액세스에서 앱을 지웁니다.

## 코드 호스트와 Jira (맥 수집기)

팀원의 PR·MR, 준 리뷰, 받은 리뷰 요청(GitHub·GitLab·Bitbucket)과 맡은 이슈·상태 변경(Jira)을 같은 맥 수집기가 읽어 올립니다. 번호·제목·상태·시각·링크·저장소(프로젝트) 이름만 받고, 코드·diff·댓글·설명·첨부는 읽지 않습니다. 부르는 경로는 아래 '이 컴퓨터 밖으로 나가는 것' 표에 전부 있고, 연결 화면에서 정한 읽는 범위 안에서만 읽습니다.

토큰은 맥에만 둡니다 — 읽기 전용 토큰을 `CHIRON_GITHUB_TOKEN`·`CHIRON_GITLAB_TOKEN`·`CHIRON_BITBUCKET_TOKEN`·`CHIRON_JIRA_TOKEN` 으로 주거나, 데이터 폴더의 `github-token`·`gitlab-token`·`bitbucket-token`·`jira-token` 파일(0600)에 둡니다. 없으면 이미 로그인한 `gh`·`glab` 을 씁니다. Jira(와 액세스 토큰이 아닌 Bitbucket Cloud)는 `이메일:API 토큰` 한 줄입니다.

## 이 컴퓨터 밖으로 나가는 것

코드의 모든 네트워크 호출을 여기 적습니다(`http.NewRequest`·`exec.Command` 로 찾은 전부). 첫 줄 말고는 켜기 전까지 아무것도 나가지 않습니다. 사용 통계·업데이트 확인은 없습니다.

| 어디로 | 무엇을 부르나 | 나가는 것 / 받는 것 | 언제 |
|---|---|---|---|
| Anthropic(이 맥의 Claude Code CLI `claude` 를 거쳐) | chiron 이 실행하는 CLI | **가명 처리한 글만**(면담 메모·연습 대화·피드백 초안). 등록 안 된 이름 후보가 남으면 보내지 않고, 보내기 전에 전송 기록을 먼저 씁니다 | 내가 AI 단계를 시작할 때 |
| 슬랙 Web API(`slack.com/api/`) | `search.messages`·`users.info`·`users.list`·`auth.test`, 지정한 CX 채널만 `conversations.history` | 내 사용자 토큰이 머리글로 나가고, 팀원의 채널 글(DM·그룹 DM·봇 제외)·사람 목록·호출 횟수를 받습니다 | 연결 › 슬랙 가져오기를 켰을 때(맥 수집기) |
| 구글 OAuth(`accounts.google.com`·`oauth2.googleapis.com`)·캘린더 API(`www.googleapis.com`) | 처음 한 번 동의(루프백 + PKCE), 토큰 갱신, `GET calendar/v3/calendars/primary/events`(`fields` 로 좁힘) | 내 일정의 id·시작·끝·참석자 이메일을 받고, 팀원과의 1:1 만 chiron 에 올립니다 | 설정 › 캘린더를 켰을 때 |
| GitHub REST API(`api.github.com`) | 지정한 저장소만 `GET repos/{owner}/{repo}/pulls`·`GET repos/{owner}/{repo}/pulls/{n}/commits` | 머지된 PR 의 번호·제목·링크·머지 시각·작성자 로그인, 그 PR 에 커밋한 사람의 로그인(봇·AI 도구 제외). 코드·변경 내용·리뷰·PR 본문은 받지 않습니다. 읽기 전용 토큰은 `CHIRON_GITHUB_TOKEN` 또는 맥 데이터 폴더의 `github-token` 파일(0600)에서만 읽고 chiron 서버에는 두지 않습니다 | CX 피드백을 켰을 때 |
| 코드 호스트 — GitHub(`api.github.com`, GitHub Enterprise Server 는 `https://<host>/api/v3/`) | `GET search/issues`(모든 질의를 읽는 범위의 `org:`·`repo:` 로 묶음)·`GET search/users`(공개 이메일 → 로그인) | 팀원 PR·리뷰·리뷰 요청의 번호·제목·상태·시각·링크·저장소. 코드·diff·댓글·PR 본문은 받지 않습니다 | 연결 › GitHub 읽는 범위가 있을 때 |
| 코드 호스트 — GitLab(`gitlab.com/api/v4/`, 셀프호스트는 `https://<host>/api/v4/`) | 읽는 범위 항목마다 `GET projects/{경로}/merge_requests`(프로젝트가 아니면 `GET groups/{경로}/merge_requests`), `author_username`·`reviewer_username` 로 좁힘. `GET users?search=`(공개 이메일 → 사용자 이름) | 팀원이 만든 MR 과 리뷰어로 지정된 MR 의 iid·제목·상태·시각·링크·프로젝트 경로. 설명·diff·노트(댓글)는 받지 않습니다 | 연결 › GitLab 읽는 범위가 있을 때 |
| 코드 호스트 — Bitbucket Cloud(`api.bitbucket.org/2.0/`)·Data Center(`https://<host>/rest/api/1.0/`) | Cloud: `GET workspaces/{ws}/pullrequests/{계정}`, `GET repositories/{ws}/{repo}/pullrequests`(리뷰어 필터, `fields` 로 좁힘), `GET repositories/{ws}`(워크스페이스 범위면 최근 갱신 저장소 20개). Data Center: `GET projects/{KEY}/repos/{repo}/pull-requests`(작성자·리뷰어 필터), `GET projects/{KEY}/repos`, `GET users?filter=`(이메일 → 사용자) | PR 의 id·제목·상태·시각·링크·저장소, 작성자·리뷰어(승인 여부). 설명·diff·댓글은 받지 않습니다 | 연결 › Bitbucket 읽는 범위가 있을 때 |
| 코드 호스트 목록 — 위와 같은 GitHub·GitLab·Bitbucket 호스트 | GitHub: `GET user`, `GET user/orgs`, `GET user/repos`(`affiliation=owner,collaborator,organization_member`), `GET orgs/{org}/members`, `GET users/{login}`(표시 이름, 앞의 200명만). GitLab: `GET groups`(`min_access_level=10`), `GET projects`(`membership=true`), `GET groups/{id}/members/all`. Bitbucket Cloud: `GET user/permissions/workspaces`, `GET repositories/{ws}`(`role=member`), `GET workspaces/{ws}/members`. Data Center: `GET projects`, `GET repos`, `GET users` | 조직·그룹·워크스페이스·프로젝트의 이름과 경로, 저장소 경로, 구성원의 계정 ID·핸들·표시 이름(호스트마다 owner 500·저장소 3000·계정 3000 까지). 이메일·설명·PR·이슈·본문은 받지 않습니다 | 연결 화면에서 목록 읽기를 누를 때(그 뒤 호스트가 켜져 있으면 하루 한 번) |
| 내 chiron 서버 | `POST /v1/collect/…` | 수집기가 읽은 것(위), 폐기할 수 있는 수집기 토큰과 함께. 모든 호출에 머리글 `X-Chiron-Collector-Run`(`hourly`·`check`), 맥의 1시간 작업은 `X-Chiron-Check-Agent`(`ok`·`missing` — 5분 확인 작업이 설치돼 launchd 에 올라가 있는지. 없으면 연결 화면이 '맥 수집기 작업을 다시 설치해야 해요'를 띄움)도 | 수집기가 돌 때마다 |
| 호스트 모드만(빌드 태그 `witems`, 기본 빌드에는 없음) | 호스트 인증 서비스 `/v1/auth/me`, 호스트의 Claude 게이트웨이 `/health`·`/v1/complete`·`/v1/stream` | 세션 쿠키, 첫 줄과 같은 가명 처리한 글 | 호스트 안에서 돌릴 때 |

피드백 초안: Claude 가 연결돼 있으면 **'AI 로 쓰기'가 기본으로 켜져 있어**, [초안 만들기]를 누르면 그 팀원의 승인한 근거를 가명 처리해 Claude 로 보냅니다. 스위치를 끄면 보내지 않고 기본 틀로 이 컴퓨터에서 만듭니다. Claude 가 연결돼 있지 않으면(`chiron --demo` 는 항상) 스위치가 꺼진 채 켤 수 없고, 아무것도 보내지 않으며 전송 기록도 남지 않습니다.

이 컴퓨터 안에서만: 브라우저 열기(`open`·`xdg-open`), 수집기 일정용 `launchctl`, 09:00 맥 알림용 `osascript`(연결 › 하루 요약, 기본 꺼짐. 수만 넣고 이름은 넣지 않으며, 수집기가 내 chiron 서버에 `GET /v1/collect/daily-summary` 로 묻습니다), 그리고 토큰이 없고 PATH 에 CLI 가 있을 때만 코드 호스트 로그인을 다시 쓰는 `gh auth token --hostname <host>`·`glab config get token --host <host>`(고정 인자, 5초 제한). 코드 호스트 토큰은 맥 밖으로 나가지 않고 chiron 에도 보내지 않습니다: `CHIRON_GITHUB_TOKEN`·`CHIRON_GITLAB_TOKEN`·`CHIRON_BITBUCKET_TOKEN` → 데이터 폴더의 `github-token`·`gitlab-token`·`bitbucket-token` 파일(0600) → 이미 로그인한 CLI(`gh auth token --hostname <host>`, `glab config get token --host <host>`) 순서로 찾습니다.

## 팀원에게 먼저 알리기

chiron 은 대화를 더 잘 준비하려는 도구라서, 만나는 팀원에게 쓴다는 걸 알립니다. 예시:

> 앞으로 1:1 에서 나눈 이야기를 chiron 이라는 메모 도구로 정리해요. 내 컴퓨터에만 저장되고, 평가·보상·순위에는 쓰지 않으며, 대화를 더 잘 준비하려는 거예요. 기록을 보고 싶거나 빼 달라고 하면 언제든 말해 주세요.

자세한 원칙(쓰지 않는 곳·모으는 것)은 [USE-POLICY.ko.md](USE-POLICY.ko.md) 에 있습니다.

## 데이터

- 내보내기: 설정 › 데이터에서 전체·팀원별 JSON·Markdown(파일에 경고 문구 포함).
- 팀원 삭제: 그 팀원의 모든 기록과, 그 팀원 가명 토큰이 든 전송 기록·조절 기록까지 지우고 DB 를 압축합니다.
- 보존: 면담 원문은 기본 보관(설정에서 '승인 후 90일 뒤 삭제'). 가져온 슬랙 원문(Witems 는 서버 DB 에 저장)도 같은 설정을 따릅니다 — '승인 후 90일 뒤 삭제'면 가져온 날부터 90일이 지나고 대기 중인 후보가 없을 때 원문을 지웁니다(중복 방지용 채널·ts 만 남김). 전송 기록은 90일 뒤 자동 삭제, 끝난 지 180일 지난 일 기록은 계산에서 제외.

## 개발

```bash
make test           # go vet + go test(태그 없이 한 번, -tags witems 로 한 번) + 웹 typecheck·lint·vitest
make build          # dist/chiron (macOS universal, 화면 포함) — 공개판, 빌드 태그 없음
make witems-web     # Witems 앱 모드 화면(Module Federation remote) — 떠도는 CSS 검사
make check-public   # Witems 전용 파일(build/witems-files.txt)을 지운 사본에서 공개판이 통과하는지
make release VERSION=vX.Y.Z   # 공개판(태그 없음)
```

빌드 태그: `witems`(Witems 앱 모드, `internal/witems` — 없으면 `CHIRON_MODE=witems` 가 시작할 때 오류로 끝남). 호스트 모드 빌드: `make witems-web build-internal`(= `GO_TAGS=witems`, Witems 이미지의 Dockerfile 도 이 태그로 빌드).

가짜 AI(시험 전용): `go build -tags chiron_fakeai` + `CHIRON_FAKE_AI=1`(운영 빌드에는 들어가지 않음) — `--demo` 는 이것을 쓰지 않고 AI 를 아예 부르지 않습니다.

## 라이선스

[MIT](LICENSE) + [USE-POLICY.ko.md](USE-POLICY.ko.md)(쓰는 사람의 약속, 라이선스를 제한하지 않음). 변경 기록: [CHANGELOG.md](CHANGELOG.md) · 기여: [CONTRIBUTING.md](CONTRIBUTING.md) · 보안: [SECURITY.md](SECURITY.md)
