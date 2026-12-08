-- 016: CX 피드백으로 본 업무 결과(2026-11-27). 추가만(표·열·색인).
-- 기능 목록 원천 = 지정한 GitHub 저장소의 머지된 PR(작성자·공동 작성자 = 누가 만들었나, 머지 시각 = 출시 근사, PR 링크 = 근거).
-- 피드백 = 지정한 CX 슬랙 채널 글(conversations.history 를 그 채널로만). 둘 다 맥 수집기가 읽어 올린다(토큰은 수집기 쪽에만).
-- 피드백 ↔ 기능 연결과 종류(칭찬·문의·불만·버그)는 AI 후보(aisend 로 가명 처리 뒤) + 사람 확정. 확정 전 후보는 어디에도 세지 않는다.

-- 팀원 ↔ GitHub 로그인(소문자). 그 로그인이 작성·공동 작성한 PR 의 기능이 '이 사람이 만든 기능'.
ALTER TABLE members ADD COLUMN github_login TEXT;
CREATE UNIQUE INDEX members_github_login ON members(github_login) WHERE github_login IS NOT NULL;

-- 기능: 머지된 PR 하나가 기능 하나로 시작한다. 사람이 여러 PR 을 한 기능으로 묶으면 묶인 쪽에 merged_into 를 둔다
-- (PR 은 그대로, 피드백도 그대로 — 셀 때 merged_into 를 따라 대표 기능으로 모은다. 풀면 merged_into 만 지운다).
CREATE TABLE cx_features (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,                   -- 처음엔 PR 제목, 사람이 고칠 수 있다
  released_at TEXT NOT NULL,             -- 출시 근사 = 그 기능 PR 중 가장 이른 머지 시각
  merged_into TEXT REFERENCES cx_features(id) ON DELETE SET NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX cx_features_merged ON cx_features(merged_into);

-- PR 메타데이터만(코드·diff·리뷰·본문은 받지 않는다).
CREATE TABLE cx_prs (
  id TEXT PRIMARY KEY,
  feature_id TEXT NOT NULL REFERENCES cx_features(id) ON DELETE CASCADE,
  repo TEXT NOT NULL,                    -- owner/name (설정에 지정한 저장소)
  number INTEGER NOT NULL,
  title TEXT NOT NULL,
  url TEXT NOT NULL,                     -- https://github.com/owner/name/pull/N
  merged_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (repo, number)
);
CREATE INDEX cx_prs_feature ON cx_prs(feature_id);

-- PR 작성자(author)와 공동 작성자(coauthor = 그 PR 커밋의 다른 GitHub 작성자). 로그인은 소문자.
CREATE TABLE cx_pr_authors (
  pr_id TEXT NOT NULL REFERENCES cx_prs(id) ON DELETE CASCADE,
  login TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('author', 'coauthor')),
  PRIMARY KEY (pr_id, login)
);
CREATE INDEX cx_pr_authors_login ON cx_pr_authors(login);

-- CX 채널 글. 글쓴이 ID 는 받지 않는다(채널·ts·링크·본문만). 본문은 면담 원문과 같은 보존 규칙
-- (설정 › 데이터 '근거 승인 후 90일 뒤 원문 삭제'면 확정 90일 뒤 text = NULL, 링크·확정 결과는 남는다).
CREATE TABLE cx_feedback (
  id TEXT PRIMARY KEY,
  channel_id TEXT NOT NULL,              -- C…(지정한 CX 채널)
  ts TEXT NOT NULL,
  permalink TEXT NOT NULL,               -- 근거 링크(슬랙 원문)
  text TEXT,                             -- NULL = 보존 정책으로 지움
  posted_at TEXT NOT NULL,
  -- AI 후보(가명 처리 뒤 보낸 결과). suggested_kind 'none' = 피드백이 아닌 글로 봄.
  suggested_feature_id TEXT REFERENCES cx_features(id) ON DELETE SET NULL,
  suggested_kind TEXT CHECK (suggested_kind IN ('praise', 'question', 'complaint', 'bug', 'none')),
  confidence REAL CHECK (confidence IS NULL OR (confidence >= 0 AND confidence <= 1)),
  reason TEXT,
  suggest_call_id TEXT,                  -- ai_calls.id (90일 뒤 지워지므로 외래 키 없음)
  suggested_at TEXT,
  -- 사람 확정: pending(확정 전) | approved(후보 그대로) | edited(고쳐서 승인) | discarded(버림 — 피드백 아님)
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'approved', 'edited', 'discarded')),
  feature_id TEXT REFERENCES cx_features(id) ON DELETE SET NULL,   -- 확정한 기능(NULL = 특정 기능과 무관한 피드백)
  kind TEXT CHECK (kind IN ('praise', 'question', 'complaint', 'bug')),
  decided_at TEXT,
  created_at TEXT NOT NULL,
  UNIQUE (channel_id, ts)
);
CREATE INDEX cx_feedback_state ON cx_feedback(state, posted_at);
CREATE INDEX cx_feedback_feature ON cx_feedback(feature_id, posted_at);
