-- 009: 슬랙 근거 자동 수집(2026-11-26). 맥 단독판 전용 — Witems 모드에서는 쓰지 않는다.
-- 범위: 리드(사용자)가 들어가 있는 채널의 그 팀원 메시지만(DM 제외). 가져온 원문은 이 컴퓨터에만 두고,
-- 근거 후보로 보낼 때는 다른 기록과 같이 가명 처리(aisend)를 거친다. 승인한 것만 근거가 된다.

-- 팀원 ↔ 슬랙 사람: 표시 이름 또는 @핸들. 비어 있으면 그 팀원은 가져오지 않는다.
ALTER TABLE members ADD COLUMN slack_name TEXT;

-- 한 번의 가져오기(팀원 1명 × 1회). 근거 후보(evidence_candidates source_kind='slack')의 source_id 가 이 id 다.
-- extraction_notes 는 meetings.extraction_notes 와 같은 모양(실명이 들어갈 수 있어 로컬에만).
CREATE TABLE slack_pulls (
  id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL,                  -- 같은 '가져오기 실행'에 묶인 팀원별 행(마지막 실행 결과 화면)
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  trigger TEXT NOT NULL,                 -- manual|schedule
  days INTEGER NOT NULL,                 -- 이번에 읽은 기간(최근 N일)
  called INTEGER NOT NULL DEFAULT 0,     -- claude -p 를 실제로 불렀나(하루 상한 계산)
  fetched INTEGER NOT NULL DEFAULT 0,    -- 계약을 통과한 메시지 수
  new_count INTEGER NOT NULL DEFAULT 0,  -- 그중 처음 가져온 것
  skipped INTEGER NOT NULL DEFAULT 0,    -- 이미 가져온 것(channel+ts)이라 건너뜀
  dropped INTEGER NOT NULL DEFAULT 0,    -- 계약 밖이라 버림(DM·기간 밖·모양 틀림)
  error_code TEXT,
  extraction_state TEXT,                 -- none|done|failed|held
  extraction_notes TEXT,
  started_at TEXT NOT NULL,
  finished_at TEXT
);
CREATE INDEX slack_pulls_member ON slack_pulls(member_id, started_at);
CREATE INDEX slack_pulls_run ON slack_pulls(run_id);

-- 가져온 메시지 원문. (channel, ts) 가 같으면 다시 가져오지 않는다.
-- 보존: 면담 원문 보존 설정(O5)을 따른다 — '근거 승인 후 90일 뒤 원문 삭제'면 대기 후보가 없는 가져오기의 text 를 비운다.
CREATE TABLE slack_messages (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  pull_id TEXT NOT NULL REFERENCES slack_pulls(id) ON DELETE CASCADE,
  channel TEXT NOT NULL,
  ts TEXT NOT NULL,
  permalink TEXT NOT NULL,
  text TEXT,                             -- NULL = 보존 정책으로 지움
  posted_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (channel, ts)
);
CREATE INDEX slack_messages_pull ON slack_messages(pull_id, posted_at);
