-- 001: design §4 data model (all tables, state tables included) + axis seed (§4 axes, §6 names).
-- Times are UTC TEXT "2006-01-02T15:04:05.000Z", ids are generated in Go (ULID), bools are 0/1.
-- Deleting a member cascades to everything recorded about them.

-- 팀원
CREATE TABLE members (
  id TEXT PRIMARY KEY,
  display_name TEXT NOT NULL,            -- 화면용(외부 전송 안 함)
  role TEXT,                             -- 예: 백엔드
  started_with_at TEXT,                  -- 함께 일하기 시작한 날
  meeting_cadence_days INTEGER NOT NULL DEFAULT 14,
  focus_hours_per_day REAL NOT NULL DEFAULT 5.0,  -- 배분용 집중 가능 시간 [제안값]
  principles_ack_at TEXT,                -- 원칙 문구 확인 시각
  archived_at TEXT,                      -- 함께 일하지 않게 됨(삭제 안내 시작)
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX members_name ON members(display_name);

-- 축(고정 6개 + 사용자 추가 가능)
CREATE TABLE axes (
  key TEXT PRIMARY KEY,                  -- 성향: intake|blocked|feedback|motivation_drivers|stress_signs|channel|custom_*
                                         -- 상태: st_stress|st_motivation|st_energy|st_engagement
  kind TEXT NOT NULL,                    -- trait(성향: 가설·확신도) | state(상태: 시점별 체크)
  scale_low TEXT, scale_high TEXT,       -- 상태 축 1·5 의 뜻(예: 스트레스 1=여유, 5=버거움)
  bad_direction TEXT,                    -- 상태 축에서 나쁜 쪽: high(스트레스) | low(동기·에너지·몰입)
  label TEXT NOT NULL,
  description TEXT NOT NULL,             -- AI 추출·에이전트 프롬프트에 들어가는 정의
  sensitive INTEGER NOT NULL DEFAULT 0,  -- stress_signs, motivation_drivers, 상태 축 = 1 (면담당 질문 수 제한)
  importance_default REAL NOT NULL DEFAULT 1.0,
  sort INTEGER NOT NULL
);

-- 시나리오: 질문 은행(시드) + 개인화된 것 (evidence 가 참조하므로 먼저 만든다)
CREATE TABLE scenarios (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,                    -- A_pref|B_past|C_situation|D_observe
  axis_key TEXT NOT NULL REFERENCES axes(key),
  text TEXT NOT NULL,
  choices TEXT,                          -- C형 선택지 JSON
  targets_situation TEXT,                -- 어떤 조건을 밝히려는가(예: 마감 압박)
  source TEXT NOT NULL,                  -- 출처 표기(Hogan 2016 변형 / 자체 초안 / AI 개인화)
  bank_id TEXT REFERENCES scenarios(id), -- 개인화본이면 원본 은행 항목
  member_id TEXT REFERENCES members(id) ON DELETE CASCADE, -- 은행 항목은 NULL
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);
CREATE INDEX scenarios_axis ON scenarios(axis_key, kind);
CREATE INDEX scenarios_member ON scenarios(member_id);

-- 근거: 승인된 것만 이 표에 들어온다
CREATE TABLE evidence (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  axis_key TEXT NOT NULL REFERENCES axes(key),
  source_kind TEXT NOT NULL,             -- meeting|observation|rehearsal_outcome|manual
  source_id TEXT,                        -- meetings.id / rehearsals.id
  observed_at TEXT NOT NULL,             -- 일어난 날(기록한 날 아님)
  mode TEXT NOT NULL,                    -- said|did  (말/행동)
  grade TEXT NOT NULL,                   -- G1 행동관찰 | G2 과거사례(말) | G3 가상선택(말) | G4 선호(말) | G5 전언
  quote TEXT NOT NULL,                   -- 원문 인용(그대로인 조각)
  situation TEXT,                        -- if 조건: "리뷰어가 선배일 때"
  behavior TEXT,                         -- then: "묻기를 미룬다"
  scenario_id TEXT REFERENCES scenarios(id),  -- 어떤 질문·과제로 얻었나(D3 측정)
  from_candidate_id TEXT,                -- 추출 후보에서 왔으면
  edited INTEGER NOT NULL DEFAULT 0,     -- 사용자가 고쳐서 승인
  excluded_at TEXT,                      -- 사용자가 '잘못 추출'로 제외(지우지 않음, 계산에서 빠짐, 되살리기 가능)
  exclude_reason TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX evidence_member_axis ON evidence(member_id, axis_key, observed_at);

-- 가설 문장(라벨·점수 없음)
CREATE TABLE hypotheses (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  axis_key TEXT NOT NULL REFERENCES axes(key),
  statement TEXT NOT NULL,               -- "범위가 열린 일을 받으면, 질문 목록을 먼저 만든다"
  situation TEXT,                        -- 조건부 규칙의 조건(없으면 일반)
  status TEXT NOT NULL DEFAULT 'active', -- active|retired
  confidence TEXT NOT NULL,              -- unknown|low|medium|high|conflict (캐시, §5-1로 재계산)
  confidence_detail TEXT NOT NULL,       -- JSON: {score, support_n, contra_n, kinds, newest_at}
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX hypotheses_member_axis ON hypotheses(member_id, axis_key, status);
CREATE TABLE hypothesis_evidence (
  hypothesis_id TEXT NOT NULL REFERENCES hypotheses(id) ON DELETE CASCADE,
  evidence_id TEXT NOT NULL REFERENCES evidence(id) ON DELETE CASCADE,
  stance TEXT NOT NULL,                  -- support|contradict
  PRIMARY KEY (hypothesis_id, evidence_id)
);
CREATE INDEX hypothesis_evidence_evidence ON hypothesis_evidence(evidence_id);

-- 면담(1:1)
CREATE TABLE meetings (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  scheduled_at TEXT, held_at TEXT,
  status TEXT NOT NULL,                  -- planned|held|recorded|skipped
  raw_note TEXT,                         -- 자유 기록 원문(로컬만)
  raw_note_purge_at TEXT,                -- 보존 정책에 따른 원문 삭제 예정
  extraction_state TEXT,                 -- none|pending|done|failed
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX meetings_member ON meetings(member_id, held_at);
-- 이번 면담에 고른 질문·과제와 결과
CREATE TABLE meeting_items (
  meeting_id TEXT NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
  scenario_id TEXT NOT NULL REFERENCES scenarios(id),
  position INTEGER NOT NULL,
  reason TEXT NOT NULL,                  -- "왜 이 질문인지"(선택 당시 계산 결과)
  picked_by TEXT NOT NULL,               -- engine|user
  outcome TEXT,                          -- asked|not_asked|declined|observed|not_observed
  PRIMARY KEY (meeting_id, scenario_id)
);
CREATE INDEX meeting_items_scenario ON meeting_items(scenario_id);
-- AI 추출 후보(승인 전 대기열)
CREATE TABLE evidence_candidates (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  source_kind TEXT NOT NULL, source_id TEXT NOT NULL,
  payload TEXT NOT NULL,                 -- 검증된 JSON(§5-3), 가명 되돌림 후
  sensitive_flags TEXT,                  -- JSON ["health", ...]
  state TEXT NOT NULL DEFAULT 'pending', -- pending|approved|edited|discarded
  decided_at TEXT, created_at TEXT NOT NULL
);
CREATE INDEX evidence_candidates_member ON evidence_candidates(member_id, state);
CREATE INDEX evidence_candidates_source ON evidence_candidates(source_kind, source_id);

-- 리허설
CREATE TABLE rehearsals (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  situation TEXT NOT NULL,
  my_prediction TEXT NOT NULL,           -- 갈래를 보기 전에 저장(잠금)
  my_prediction_at TEXT NOT NULL,
  persona_snapshot TEXT NOT NULL,        -- 당시 주입한 근거·가설 id 목록 JSON(재현용)
  actual_reaction TEXT,                  -- 실제 결과
  actual_branch_id TEXT,                 -- 맞은 갈래(NULL=없음)
  my_prediction_hit REAL,                -- 1|0.5|0
  outcome_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX rehearsals_member ON rehearsals(member_id, created_at);
CREATE TABLE rehearsal_branches (
  id TEXT PRIMARY KEY,
  rehearsal_id TEXT NOT NULL REFERENCES rehearsals(id) ON DELETE CASCADE,
  rank INTEGER NOT NULL,                 -- 1 = 에이전트가 가장 그럴 듯하다고 본 것
  summary TEXT NOT NULL, sample_reply TEXT NOT NULL,
  basis TEXT NOT NULL,                   -- JSON [{axis_key, hypothesis_id, evidence_ids}]
  from_unknown INTEGER NOT NULL DEFAULT 0 -- 모름 축에서 넓힌 갈래
);
CREATE INDEX rehearsal_branches_rehearsal ON rehearsal_branches(rehearsal_id, rank);
CREATE TABLE rehearsal_turns (
  id TEXT PRIMARY KEY,
  rehearsal_id TEXT NOT NULL REFERENCES rehearsals(id) ON DELETE CASCADE,
  branch_id TEXT REFERENCES rehearsal_branches(id),
  speaker TEXT NOT NULL,                 -- me|agent|coach
  text TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE INDEX rehearsal_turns_rehearsal ON rehearsal_turns(rehearsal_id, created_at);
CREATE INDEX rehearsal_turns_branch ON rehearsal_turns(branch_id);

-- 일 배분
CREATE TABLE work_types (
  key TEXT PRIMARY KEY, label TEXT NOT NULL, archived INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE work_items (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  type_key TEXT NOT NULL REFERENCES work_types(key),
  title TEXT NOT NULL,
  estimate_hours REAL NOT NULL,          -- 시작 전 추정(집중 시간)
  estimate_by TEXT NOT NULL,             -- me|member(면담에서 들은 값)
  started_at TEXT, finished_at TEXT,
  actual_hours REAL,                     -- 실제 집중 시간(방해 요인 시간 제외)
  status TEXT NOT NULL,                  -- planned|in_progress|done|dropped
  external_ref TEXT,                     -- 다음 버전 Jira 키(지금은 NULL)
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX work_items_member_type ON work_items(member_id, type_key, finished_at);
CREATE INDEX work_items_type ON work_items(type_key, finished_at);
CREATE TABLE work_interruptions (       -- 방해 요인: 개인 속도에서 분리
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  work_item_id TEXT REFERENCES work_items(id) ON DELETE SET NULL,
  kind TEXT NOT NULL,                    -- incident|review_wait|leave|oncall|other
  starts_on TEXT NOT NULL, ends_on TEXT, -- 예정(휴가·온콜)도 여기
  hours REAL,                            -- 하루 중 뺄 시간(휴가는 하루 전체)
  planned INTEGER NOT NULL DEFAULT 0,
  note TEXT, created_at TEXT NOT NULL
);
CREATE INDEX work_interruptions_member ON work_interruptions(member_id, starts_on);
CREATE INDEX work_interruptions_item ON work_interruptions(work_item_id);
CREATE TABLE forecasts (                 -- D2 측정용 예측 고정본
  id TEXT PRIMARY KEY,
  work_item_id TEXT REFERENCES work_items(id) ON DELETE CASCADE,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  made_at TEXT NOT NULL,
  p05_hours REAL, p25_hours REAL, p50_hours REAL, p75_hours REAL, p95_hours REAL,
  p50_date TEXT, p90_date TEXT,
  model_detail TEXT NOT NULL             -- JSON {n_pk, n_p, mu0, mu, sigma, kappa, ...}
);
CREATE INDEX forecasts_member ON forecasts(member_id, made_at);
CREATE INDEX forecasts_item ON forecasts(work_item_id);
CREATE TABLE estimate_reviews (          -- 면담에서 팀원이 확인·정정한 기록
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  type_key TEXT NOT NULL REFERENCES work_types(key),
  shown_ratio REAL NOT NULL,             -- 사용자가 보여 준(말로 전한) 배수
  member_view TEXT NOT NULL,             -- "리뷰 대기 빼면 1.1배쯤" 같은 원문
  corrected_ratio REAL,                  -- 팀원이 말한 값(있으면)
  reviewed_at TEXT NOT NULL
);
CREATE INDEX estimate_reviews_member ON estimate_reviews(member_id, type_key, reviewed_at);

-- 신호
CREATE TABLE signals (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  rule_key TEXT NOT NULL,                -- delay_streak|no_meeting|conflict_rise|stress_new|state_drop|state_low_streak|state_stale
  fingerprint TEXT NOT NULL,             -- 같은 근거로 다시 뜨지 않게
  basis TEXT NOT NULL,                   -- JSON 근거(work_item_ids, evidence_ids, 날짜)
  state TEXT NOT NULL DEFAULT 'open',    -- open|snoozed|dismissed|resolved
  snooze_until TEXT, dismiss_reason TEXT,
  created_at TEXT NOT NULL, resolved_at TEXT,
  UNIQUE (rule_key, fingerprint)
);
CREATE INDEX signals_member ON signals(member_id, state);

-- 가명 처리
CREATE TABLE pseudonym_entries (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,                    -- person|org|team|project|customer|place|other
  member_id TEXT REFERENCES members(id) ON DELETE CASCADE,
  surface TEXT NOT NULL,                 -- 실제 표기: "지은", "Jieun", "김지은", "JE"
  token TEXT NOT NULL,                   -- "⟦P3⟧"  (사람별 고정)
  auto INTEGER NOT NULL DEFAULT 0,       -- 팀원 등록 시 자동 생성
  UNIQUE (surface)
);
CREATE INDEX pseudonym_entries_member ON pseudonym_entries(member_id);
CREATE TABLE ai_calls (                  -- 외부 전송 기록(로컬 감사용)
  id TEXT PRIMARY KEY,
  purpose TEXT NOT NULL,                 -- extract|scenario_rephrase|persona|coach|hypothesis
  sent_text TEXT NOT NULL,               -- 가명 처리된 본문 그대로
  leak_check TEXT NOT NULL,              -- JSON {passed, hits:[]}
  model TEXT, latency_ms INTEGER, status TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX ai_calls_created ON ai_calls(created_at);

-- 상태 체크(시점별 기록). 고치기는 새 행 + supersedes_id, 원래 행은 남는다
CREATE TABLE state_checks (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  axis_key TEXT NOT NULL REFERENCES axes(key),   -- kind = state 인 축만
  observed_at TEXT NOT NULL,             -- 그 상태를 본·들은 날
  level INTEGER,                         -- 1~5, NULL = '모름'(체크했지만 모름)
  basis_note TEXT NOT NULL,              -- 근거 한 줄(필수)
  basis_mode TEXT NOT NULL,              -- said(본인이 말함) | did(내가 봄)
  source_kind TEXT NOT NULL,             -- meeting|observation|manual|candidate
  source_id TEXT,                        -- meetings.id 등
  candidate_id TEXT,                     -- AI 후보에서 확정했으면
  supersedes_id TEXT REFERENCES state_checks(id), -- 덮어쓴 원래 체크
  override_reason TEXT,                  -- 덮어쓰기 사유(supersedes_id 가 있으면 필수)
  excluded_at TEXT, exclude_reason TEXT, -- 제외(계산·그래프에서 빠짐)
  created_at TEXT NOT NULL
);
CREATE INDEX state_checks_member ON state_checks(member_id, axis_key, observed_at);
CREATE INDEX state_checks_supersedes ON state_checks(supersedes_id);

-- AI 가 낸 상태 체크 후보: 축 + 인용만, 단계는 사용자가 고른다
CREATE TABLE state_candidates (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  axis_key TEXT NOT NULL REFERENCES axes(key),
  source_kind TEXT NOT NULL, source_id TEXT NOT NULL,
  quote TEXT NOT NULL,                   -- 원문 부분 문자열(검증)
  quote_kind TEXT NOT NULL,              -- self_report(팀원 본인 말) | user_assessment(사용자가 쓴 평가·관찰)
  stated_level INTEGER,                  -- 원문에 숫자·단계가 명시된 경우만("본인이 5점 중 2라고 함"), 그 외 NULL
  state TEXT NOT NULL DEFAULT 'pending', -- pending|confirmed|discarded
  decided_at TEXT, created_at TEXT NOT NULL
);
CREATE INDEX state_candidates_member ON state_candidates(member_id, state);

-- 사용자가 한 조치
CREATE TABLE interventions (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,                    -- reduce_load|role_change|praise_public|praise_private|meeting|rest|support|other
  summary TEXT NOT NULL,                 -- "리뷰 당번 빼기"
  reason TEXT,                           -- 왜 했나(사용자 메모)
  started_on TEXT NOT NULL, ended_on TEXT,
  related_signal_id TEXT REFERENCES signals(id) ON DELETE SET NULL,
  related_work_item_id TEXT REFERENCES work_items(id) ON DELETE SET NULL,
  reflection TEXT,                       -- 사용자 회고(본인 의견 포함)
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX interventions_member ON interventions(member_id, started_on);
CREATE INDEX interventions_signal ON interventions(related_signal_id);
CREATE INDEX interventions_work_item ON interventions(related_work_item_id);

-- 신호 민감도(전체 기본 + 팀원별 덮어쓰기)
CREATE TABLE signal_rules (
  rule_key TEXT NOT NULL,
  member_id TEXT REFERENCES members(id) ON DELETE CASCADE, -- NULL = 전체 기본
  enabled INTEGER NOT NULL DEFAULT 1,
  params TEXT NOT NULL,                  -- JSON, 규칙별 문턱(§5-6 표)
  reason TEXT,                           -- 팀원별 덮어쓰기 사유
  updated_at TEXT NOT NULL,
  PRIMARY KEY (rule_key, member_id)
);
CREATE INDEX signal_rules_member ON signal_rules(member_id);

-- 축 가중치(근거 등급 무게·축 중요도). member_id NULL = 전체
CREATE TABLE axis_weights (
  axis_key TEXT NOT NULL REFERENCES axes(key),
  member_id TEXT REFERENCES members(id) ON DELETE CASCADE,
  importance REAL,                       -- §5-2 I(a) 덮어쓰기
  grade_weights TEXT,                    -- JSON {"G4":0.8} 덮어쓰기
  updated_at TEXT NOT NULL,
  PRIMARY KEY (axis_key, member_id)
);
CREATE INDEX axis_weights_member ON axis_weights(member_id);
-- 조절 이력(언제·무엇을·왜 — 첫 검증 조정 기록 겸용)
CREATE TABLE tuning_log (
  id TEXT PRIMARY KEY, target TEXT NOT NULL, before TEXT, after TEXT, reason TEXT, created_at TEXT NOT NULL
);

CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);

-- 축 시드: 성향 6(§6-1~§6-6) + 상태 4(§5-7). 민감 축 = 동기 요인·스트레스 드러남·상태 축 전부(§4).
INSERT INTO axes (key, kind, scale_low, scale_high, bad_direction, label, description, sensitive, importance_default, sort) VALUES
  ('intake', 'trait', NULL, NULL, NULL, '일 받는 방식',
   '새 일을 받을 때 무엇이 정해져 있기를 바라고, 받은 뒤 처음에 무엇을 하는지(질문 시점·범위가 열린 일·우선순위가 바뀔 때).', 0, 1.0, 10),
  ('blocked', 'trait', NULL, NULL, NULL, '막혔을 때 행동',
   '일이 막혔을 때 언제·누구에게 도움을 청하는지, 혼자 붙잡는 시간과 그 기준, 막힘을 드러내는 방식.', 0, 1.0, 20),
  ('feedback', 'trait', NULL, NULL, NULL, '피드백 수용',
   '피드백을 어떤 매체·시점에 받기를 바라고, 받은 뒤 첫 반응(질문·수정·반론)과 이후 반영 방식.', 0, 1.0, 30),
  ('motivation_drivers', 'trait', NULL, NULL, NULL, '동기 요인',
   '무엇이 일할 동기를 주는지(도전·인정·성장·여유 등). 지금 의욕이 얼마나 있는지는 상태 축(동기)에서 다룬다.', 1, 1.0, 40),
  ('stress_signs', 'trait', NULL, NULL, NULL, '스트레스 드러남',
   '부담이 클 때 어떤 말·행동 신호로 드러나고 무엇이 도움 되는지. 관찰된 말·행동만 다루며 감정을 추론하지 않는다.', 1, 1.0, 50),
  ('channel', 'trait', NULL, NULL, NULL, '소통 채널',
   '급한 일·급하지 않은 일을 어디로 연락받기를 바라는지, 글/말·길이·연락받기 어려운 시간대.', 0, 1.0, 60),
  ('st_stress', 'state', '여유 있음', '버거워함', 'high', '스트레스(버거움)',
   '지금 맡은 일이 얼마나 버거운지에 대한 사용자의 판단(1 여유 있음 ~ 5 버거워함). 근거 한 줄 필수.', 1, 1.0, 110),
  ('st_motivation', 'state', '의욕 없어 보임', '의욕 큼', 'low', '동기(의욕)',
   '지금 일에 대한 의욕에 대한 사용자의 판단(1 의욕 없어 보임 ~ 5 의욕 큼). 근거 한 줄 필수.', 1, 1.0, 120),
  ('st_energy', 'state', '지쳐 있음', '넘침', 'low', '에너지',
   '지금 남은 힘에 대한 사용자의 판단(1 지쳐 있음 ~ 5 넘침). 근거 한 줄 필수.', 1, 1.0, 130),
  ('st_engagement', 'state', '일에 거의 못 붙음', '깊이 몰입', 'low', '몰입',
   '지금 일에 얼마나 붙어 있는지에 대한 사용자의 판단(1 일에 거의 못 붙음 ~ 5 깊이 몰입). 근거 한 줄 필수.', 1, 1.0, 140);

-- 선호 자체가 답인 축은 G4(선호) 무게를 0.8 로(§5-1 표 아래 주석).
INSERT INTO axis_weights (axis_key, member_id, importance, grade_weights, updated_at) VALUES
  ('channel', NULL, NULL, '{"G4":0.8}', '2026-11-25T00:00:00.000Z');
