-- 028: 슬랙 이어 받기(2026-12-03). 추가만(표 1개).
-- 수집기는 한 실행에 팀원마다 글 200개까지만 읽는다. 다 못 읽은 범위(되긁기 56일, 상한에 걸린 읽기,
-- 속도 제한 등으로 실패한 읽기)는 여기 남아, 다음 실행이 주기를 기다리지 않고 이어 읽는다.
-- 읽는 범위: 첫날 = opened_at 의 서버 날짜 - days, read_before 가 있으면 그 날 전까지(NULL = 오늘까지).
-- 글 본문은 여기 없다(범위와 상태만).
CREATE TABLE slack_resume (
  member_id TEXT PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
  reason TEXT NOT NULL CHECK (reason IN ('backfill', 'cap', 'retry')),
  days INTEGER NOT NULL CHECK (days BETWEEN 1 AND 366),
  read_before TEXT,
  opened_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  done_at TEXT
);

-- 되긁기 기준이 8주(56일)로 바뀌었다: 지금 있는 팀원도 한 번 56일을 읽는다(이미 받은 글은 건너뛴다).
-- 슬랙 가져오기가 꺼져 있으면 읽지 않고, 7일 안에 못 읽으면 저절로 닫힌다(store.SlackResumeWindow).
INSERT INTO slack_resume (member_id, reason, days, opened_at, updated_at)
  SELECT id, 'backfill', 56, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
  FROM members WHERE archived_at IS NULL AND TRIM(COALESCE(slack_name, '')) <> '';
