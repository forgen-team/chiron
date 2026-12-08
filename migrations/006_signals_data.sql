-- 006: 단계 6(S6-1·S6-2) — 신호 입력·저장, 데이터 보존.

-- 충돌 기간 이력(§5-6 conflict_rise "최근 30일에 새로 '충돌'이 된 가설", "직전 30일보다 충돌 축 수 증가").
-- 가설의 확신도가 '충돌'로 바뀐 때·벗어난 때를 [{"since": "...", "until": "..."}] JSON 으로 남긴다
-- (until 없음 = 아직 충돌). 확신도 캐시를 다시 계산할 때(근거 추가·제외·후보 승인)와 신호 계산 때
-- 관측된 변화만 기록한다 — 과거를 근거 시각으로 거슬러 재구성하지 않는다([추정] §5-1 최근성 감쇠로
-- 확신도는 글이 없어도 바뀌므로, '언제 충돌이 됐나'는 관측 시점이 가장 정직한 값).
-- 표를 새로 두지 않고 가설 행에 두어 가설·팀원 삭제와 함께 지워진다(§8-3 CASCADE).
ALTER TABLE hypotheses ADD COLUMN conflict_history TEXT NOT NULL DEFAULT '[]';
-- 이미 충돌인 가설: 마지막으로 고친 때부터 충돌이었다고 본다([추정] 더 이른 시점은 알 수 없음).
UPDATE hypotheses SET conflict_history = json_array(json_object('since', updated_at)) WHERE confidence = 'conflict';

-- 사용자가 신호에서 "확인함"(stress_new)·"다룸"(delay_streak)을 누른 때(§5-6 끝나는 조건).
-- signals.Ack 로 규칙 계산에 들어간다. 넘기기(dismissed)와 다르다: 같은 규칙의 그 뒤 신호는 다시 뜬다.
ALTER TABLE signals ADD COLUMN acked_at TEXT;
