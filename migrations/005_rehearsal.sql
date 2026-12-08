-- 단계 4(S4-2·S4-3): 리허설 결과 기록 뒤 G1 근거 후보 추출(§5-4 보정 행동 1)의 상태와 메모.
-- rehearsals 표는 001 에 있다. 예측을 잠그기 전에는 my_prediction·my_prediction_at 이 '' 이다
-- (NOT NULL 열이라 빈 글자로 '아직 안 적음'을 나타낸다 — 서버가 갈래 생성 전에 이것을 확인해 409).

-- 추출 상태(none|pending|done|failed)와 메모(JSON: 마지막 전송 id, 성+이름으로 묶은 표기 확인 여부, 버린 항목 이유 수).
-- 실명이 들어갈 수 있어 ai_calls 가 아니라 리허설 행(로컬)에 둔다(meetings.extraction_notes 와 같은 모양).
ALTER TABLE rehearsals ADD COLUMN extraction_state TEXT;
ALTER TABLE rehearsals ADD COLUMN extraction_notes TEXT;
