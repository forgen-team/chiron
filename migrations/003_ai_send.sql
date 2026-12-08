-- 단계 3(S3-2·S3-4): 외부 전송 기록·가명 예외·면담 추출 메모.

-- 전송 기록(§4 ai_calls)에 응답과 출처를 붙인다. 보낸 글(sent_text)·응답은 가명본 그대로이고,
-- leak_check 에는 발견 종류·토큰만 남긴다(실명 0, §10 단계 3 검증).
-- member_id: 팀원 삭제 때 그 팀원의 전송 기록도 지운다(§8-3).
ALTER TABLE ai_calls ADD COLUMN member_id TEXT REFERENCES members(id) ON DELETE CASCADE;
ALTER TABLE ai_calls ADD COLUMN source_kind TEXT;          -- meeting|rehearsal|…
ALTER TABLE ai_calls ADD COLUMN source_id TEXT;
ALTER TABLE ai_calls ADD COLUMN response_text TEXT;        -- 모델 응답(가명본 그대로)
ALTER TABLE ai_calls ADD COLUMN error_code TEXT;           -- 실패 코드(claude_not_logged_in, gateway_unreachable …)
CREATE INDEX ai_calls_source ON ai_calls(source_kind, source_id);
CREATE INDEX ai_calls_member ON ai_calls(member_id);

-- "이름이 아니에요"(§7-3 ③) 예외 목록은 새 표 없이 settings('pseudonym_exceptions', JSON 배열)에 둔다.

-- 면담 추출 메모(JSON): 마지막 전송 id, 성+이름으로 묶은 표기(surname_joined) 확인 여부, 버린 항목 이유 수 등.
-- 실명이 들어갈 수 있어 ai_calls 가 아니라 면담 행(로컬)에 둔다.
ALTER TABLE meetings ADD COLUMN extraction_notes TEXT;

-- 준비한 질문별 한 줄 답 요지(§10 위험 표: "면담 직후 질문별 한 줄 입력칸(물었음 → 답 요지)").
-- 추출 때 자유 기록 뒤에 붙여 가명 처리를 거쳐 보내고, 인용 대상이 된다.
ALTER TABLE meeting_items ADD COLUMN answer_note TEXT;

-- 후보 결정 결과(JSON): 승인으로 만든 evidence id·hypothesis id — 되돌리기에 쓴다.
ALTER TABLE evidence_candidates ADD COLUMN decision TEXT;
