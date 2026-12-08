-- 008: 남은 구현 R3·R4·R5 (팀원·준비·리허설 마감).

-- R4 가설 은퇴(§4 hypotheses.status = retired): 언제·왜 은퇴했는지. 되살리면 둘 다 NULL 로 돌아간다.
-- 은퇴한 가설은 확신도·시나리오·페르소나 계산에서 빠진다(status = 'active' 만 읽음, §5-1).
ALTER TABLE hypotheses ADD COLUMN retired_at TEXT;
ALTER TABLE hypotheses ADD COLUMN retire_reason TEXT;

-- R3 리허설 피드백 "첫마디에 이유·맥락을 말했나"(§5-4 규칙, 사용자가 체크)를 갈래별 연습 기록에 남긴다.
-- NULL = 아직 체크 안 함, 1 = 말했음, 0 = 말하지 않음. D1 적중률(rehearsals.my_prediction_hit 등)과는 따로 둔다.
ALTER TABLE rehearsal_branches ADD COLUMN gave_reason_first INTEGER;
ALTER TABLE rehearsal_branches ADD COLUMN gave_reason_checked_at TEXT;

-- R5 원칙 문구 확인을 첫 실행에 한 번만: settings 'principles_ack_at' 에 확인 시각을 둔다.
-- 이미 팀원을 등록하며 확인한 사람은 가장 이른 확인 시각을 옮겨 다시 묻지 않는다.
INSERT OR IGNORE INTO settings (key, value)
  SELECT 'principles_ack_at', MIN(principles_ack_at) FROM members WHERE principles_ack_at IS NOT NULL HAVING COUNT(*) > 0;
