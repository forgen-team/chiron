-- 024: 팀원 추가 = 30일 되긁기 · GitHub·Jira 활동(2026-12-02, v5 ④). 추가만(칼럼 1개, 표 3개).
-- 맥 수집기가 리드의 토큰으로 읽고 메타데이터만 올린다: GitHub 은 PR·리뷰·리뷰 요청(번호·제목·상태·시각·링크),
-- Jira 는 맡은 이슈(키·제목·상태·시각·링크). 코드·diff·PR 본문·댓글·첨부는 계약에 칸이 없다.
-- 슬랙 글(slack_messages)과 1:1(meetings)은 원래 표에서 읽어 활동 탭에 함께 보인다(여기 복사하지 않음).
-- 점수·순위·팀원 간 비교에는 쓰지 않는다 — 활동 탭, 요즘 변화의 근거, 약속 따라가기(⑥)만 읽는다.

-- Jira 계정: accountId 또는 이메일. 이메일이면 수집기가 Jira 사용자 검색으로 accountId 를 찾아 바꿔 둔다.
-- 비어 있으면 슬랙 사람 목록의 이메일로 찾는다(캘린더 연결과 같은 결).
ALTER TABLE members ADD COLUMN jira_account TEXT;

CREATE TABLE activity_events (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  source TEXT NOT NULL CHECK (source IN ('g', 'j')),
  -- g: pr_opened | pr_merged | pr_closed | review | review_requested
  -- j: assigned | status
  kind TEXT NOT NULL,
  ext_key TEXT NOT NULL,          -- '#2231' 또는 'PAY-412'
  title TEXT NOT NULL,            -- PR·이슈 제목(본문 아님)
  state TEXT,                     -- PR: open|merged|closed, Jira: 상태 이름
  place TEXT,                     -- 'owner/repo' 또는 Jira 프로젝트 키
  at TEXT NOT NULL,               -- 일이 일어난 시각(UTC)
  url TEXT,
  ext_id TEXT NOT NULL,           -- 같은 일을 다시 올려도 한 줄(출처 안에서 고유)
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (member_id, source, ext_id)
);
CREATE INDEX activity_events_member_at ON activity_events (member_id, at);
CREATE INDEX activity_events_key ON activity_events (ext_key);

-- 되긁기: 팀원을 추가하면 한 줄. GitHub·Jira 는 출처별 상태(pending|done|failed|off)와 읽은 수를 둔다.
-- 슬랙(30일 '지금 가져오기')과 마지막 단계(슬랙 글에서 뽑은 '확인할 초안' 수)는 slack_pulls·근거 후보에서 읽을 때 계산한다.
CREATE TABLE backfill_requests (
  member_id TEXT PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
  days INTEGER NOT NULL DEFAULT 30,
  requested_at TEXT NOT NULL,
  github_state TEXT NOT NULL DEFAULT 'pending',
  github_prs INTEGER NOT NULL DEFAULT 0,
  github_reviews INTEGER NOT NULL DEFAULT 0,
  jira_state TEXT NOT NULL DEFAULT 'pending',
  jira_count INTEGER NOT NULL DEFAULT 0,
  error TEXT                      -- 마지막 실패 코드(github_auth 등), 화면 문구는 사전에서
);

-- 출처별 마지막으로 읽은 때(평소 수집이 그 뒤부터 읽는다). 되긁기와 별개.
CREATE TABLE activity_sync (
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  source TEXT NOT NULL CHECK (source IN ('g', 'j')),
  synced_at TEXT NOT NULL,
  error TEXT,
  PRIMARY KEY (member_id, source)
);
