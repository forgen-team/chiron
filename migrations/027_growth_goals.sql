-- 027: 성장 기록(2026-12-03, v5 ⑦). 추가만(표 2개·색인).
-- 팀원 페이지 '성장 기록' 탭: 이번 분기 목표(밀어줄 방향) + 근거를 종류별 칸(받은 감사·해낸 것·어려웠던 것)으로.
-- 목표는 분기(YYYY-Qn)마다 하나. 없으면 화면은 성향 표현(022)의 밀어줄 방향을 보여 준다.
-- 칸에는 승인된 근거(evidence)를 읽을 때 나눠 넣고(저장하지 않음), 팀장이 직접 적은 기록(growth_notes)을 더한다.
-- 점수·순위·팀원 간 비교에는 쓰지 않는다. 마크다운 복사는 브라우저 클립보드에만 넣는다.

CREATE TABLE growth_goals (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  quarter TEXT NOT NULL,                         -- 2026-Q4
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (member_id, quarter)
);

CREATE TABLE growth_notes (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('thx', 'did', 'hard')),   -- 받은 감사 | 해낸 것 | 어려웠던 것
  text TEXT NOT NULL,
  happened_on TEXT NOT NULL,                     -- YYYY-MM-DD(있었던 날)
  created_at TEXT NOT NULL
);
CREATE INDEX growth_notes_member ON growth_notes(member_id, happened_on);
