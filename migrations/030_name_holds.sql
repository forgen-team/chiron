-- 030: 이름 후보 보류 줄이기(설계 결정 19, 2026-12-03). 추가만(열 1개, 표 2개).
-- ① 슬랙 사람 목록(slack_people)의 실명·이름·표시명을 팀원 아닌 사람으로 사전에 자동으로 넣는다.
--    slack_user_id 가 있는 항목 = '슬랙에서 자동'. 수집 때마다 맞춘다.
ALTER TABLE pseudonym_entries ADD COLUMN slack_user_id TEXT;

-- 사용자가 지운 '슬랙에서 자동' 표기: 다음 수집 때 다시 넣지 않는다(실명이라 로컬에만).
CREATE TABLE pseudonym_slack_skips (
  surface TEXT PRIMARY KEY,
  created_at TEXT NOT NULL
);

-- ② 사전에 없어 ⟦X1⟧ 로 가려 보낸 낱말(가린 낱말). 원문은 로컬에만, 전송 기록(ai_calls)에는 토큰만.
--    가명 사전 화면에서 이름으로 등록하거나 '이름이 아니에요'로 돌리면 지운다.
CREATE TABLE masked_words (
  word TEXT PRIMARY KEY,
  times INTEGER NOT NULL DEFAULT 1,
  first_at TEXT NOT NULL,
  last_at TEXT NOT NULL
);
