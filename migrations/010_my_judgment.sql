-- 010: 내 판단·판단 점검(2026-11-26).
-- 팀장이 적은 팀원에 대한 판단(인상·해석)은 '검증할 가설'이다. 판단 자체는 근거로 세지 않는다 —
-- 확신도는 '모름'에서 시작하고, 면담·관찰·슬랙 근거가 승인돼 붙어야 오른다(§5-1 등급표 그대로).

-- 가설의 출처: evidence(근거를 승인하며 생긴 가설·직접 적은 가설) | judgment(내 판단).
ALTER TABLE hypotheses ADD COLUMN origin TEXT NOT NULL DEFAULT 'evidence';

-- 판단 점검 1회: 언제·어떤 판단을·어떤 근거 범위로 봤는지. 결과(인용)는 judgment_findings.
-- scope: JSON {evidenceIds:[], slackMessageIds:[], slackSince, slackDays} — 보낸 근거·메시지 범위(가명 처리 전 id 만).
-- notes: JSON {callId, rejected:{reason:n}, errorCode} — 버린 항목의 이유(§5-3 "버리고 이유를 로그"와 같은 모양).
CREATE TABLE judgment_checks (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  hypothesis_ids TEXT NOT NULL,          -- JSON 대상 판단(가설) id 목록
  scope TEXT NOT NULL,
  state TEXT NOT NULL,                   -- done|failed|held
  notes TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX judgment_checks_member ON judgment_checks(member_id, created_at);

-- 판단 점검이 찾은 인용 하나: 그 판단을 뒷받침(supports)하거나 어긋나는(contradicts) 근거·슬랙 인용.
-- quote 는 서버가 '보낸 가명본의 부분 문자열'임을 확인한 뒤 원문으로 되돌린 조각(로컬에만).
-- 슬랙 인용은 '근거 후보로 넣기'로 evidence_candidates(source slack)를 만들 수 있다(candidate_id).
CREATE TABLE judgment_findings (
  id TEXT PRIMARY KEY,
  check_id TEXT NOT NULL REFERENCES judgment_checks(id) ON DELETE CASCADE,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  hypothesis_id TEXT NOT NULL REFERENCES hypotheses(id) ON DELETE CASCADE,
  verdict TEXT NOT NULL,                 -- supports|contradicts
  source_kind TEXT NOT NULL,             -- evidence|slack
  evidence_id TEXT REFERENCES evidence(id) ON DELETE SET NULL,
  slack_message_id TEXT REFERENCES slack_messages(id) ON DELETE SET NULL,
  quote TEXT NOT NULL,                   -- '' = 보존 설정으로 원문 지움
  reason TEXT,                           -- AI 가 쓴 한 줄 설명(금지어 검사 통과한 것만, 없으면 NULL)
  candidate_id TEXT,                     -- 근거 후보로 넣었으면 evidence_candidates.id
  position INTEGER NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX judgment_findings_check ON judgment_findings(check_id, position);
