-- 026: 약속(2026-12-02, v5 ⑥). 추가만(표·색인).
-- 1:1 에서 한 약속: 누구 몫(팀장 lead / 팀원 member), 내용, 기한, 붙인 이슈·PR 키(Jira PAY-412 · GitHub #2231).
-- 상태는 todo(할 일)·doing(진행 중)·done(끝남)만 저장한다. '기한 지남'은 읽을 때 기한과 오늘로 정한다(저장하면 날이 지나며 낡는다).
-- 붙인 키는 수집기 활동(④ activity_events)으로 Jira 상태·PR 머지를 따라가고, 끝난 것처럼 보이면 완료 후보(candidate_at)로 둔다 —
-- 끝남은 팀장이 확정한다. carried_at 은 '다음 1:1 로 넘김'(1:1 준비가 읽어 안건으로 올린다).

CREATE TABLE promises (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  owner TEXT NOT NULL CHECK (owner IN ('lead', 'member')),
  text TEXT NOT NULL,
  due_on TEXT,                                   -- YYYY-MM-DD
  link_source TEXT CHECK (link_source IN ('j', 'g')),   -- j = Jira, g = GitHub
  link_key TEXT,                                 -- PAY-412 | #2231
  link_state TEXT,                               -- 마지막으로 본 상태: todo|wip|review|done (Jira) · open|merged|closed (GitHub)
  link_prev_state TEXT,                          -- 그 전 상태(“할 일 → 진행 중” 표시)
  link_checked_at TEXT,
  status TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'doing', 'done')),
  meeting_id TEXT REFERENCES meetings(id) ON DELETE SET NULL,   -- 만든 1:1(없으면 1:1 밖에서 적음)
  candidate_at TEXT,                             -- 완료 후보가 된 때(팀장 확정 전)
  carried_at TEXT,                               -- 다음 1:1 로 넘긴 때
  done_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX promises_member ON promises(member_id, status, due_on);
CREATE INDEX promises_link ON promises(link_key) WHERE link_key IS NOT NULL;
