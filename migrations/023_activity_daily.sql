-- 023: 요즘 변화(2026-12-02, v5 ③). 추가만(표).
-- 팀원·날짜(서울 날짜)별 슬랙 활동 집계. 서버가 slack_messages 에서 매일(신호를 다시 볼 때) 다시 계산한다.
-- 원문은 90일 뒤 지워지지만 이 집계는 남아 본인의 지난 8주와 비교할 수 있다. 숫자만 두고 글은 두지 않는다.
-- 점수·순위·다른 사람과의 비교에는 쓰지 않는다 — 신호 규칙(tone_shorter·tone_plainer·posts_drop·reply_slower·
-- late_night·weekend)과 팀원 페이지 '요즘 변화'만 읽는다. 규칙 기본값은 코드의 프리셋(보통)에 있다.

CREATE TABLE activity_daily (
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  day TEXT NOT NULL,                        -- YYYY-MM-DD (Asia/Seoul)
  posts INTEGER NOT NULL DEFAULT 0,         -- 채널 글 수
  measured INTEGER NOT NULL DEFAULT 0,      -- 길이·표현을 잰 글 수(원문이 남아 있던 글)
  chars_total INTEGER NOT NULL DEFAULT 0,   -- 잰 글의 글자 수 합
  expressive INTEGER NOT NULL DEFAULT 0,    -- 잰 글 중 느낌표·이모지가 든 글 수
  reply_secs TEXT NOT NULL DEFAULT '[]',    -- JSON 배열: 스레드 답까지 걸린 초(그날 단 답마다)
  late_night INTEGER NOT NULL DEFAULT 0,    -- 22시 이후(5시 전 포함) 글 수
  weekend INTEGER NOT NULL DEFAULT 0,       -- 토·일 글 수
  by_source TEXT NOT NULL DEFAULT '{}',     -- JSON: 출처별 수 {"s": n} (④ 에서 g·j 가 더해진다)
  updated_at TEXT NOT NULL,
  PRIMARY KEY (member_id, day)
);
