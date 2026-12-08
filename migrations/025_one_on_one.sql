-- 025: 1:1 준비 → 진행 → 후속(2026-12-03, v5 ⑤). 추가만(칼럼 1개, 표 2개).
-- 함께 보는 메모는 기존 면담 기록(meetings.raw_note)을 그대로 쓴다 — 보관 기간·내보내기·근거 후보 뽑기가 이미 그 칸을 읽는다.
-- 나만 보는 메모(private_note)는 AI 로 보내지 않고, 팀원에게 보낼 정리·약속·근거 어디에도 들어가지 않는다.

ALTER TABLE meetings ADD COLUMN private_note TEXT;

-- 이야깃거리: 팀원 안건(section member)과 이야기할 것(section talk).
-- source: s 슬랙·요즘 변화 | g GitHub | j Jira | m 팀원이 말한 것 | l 리드가 더한 것.
-- auto_key 는 활동·신호에서 채운 줄의 키(같은 1:1 에 한 번만, 빼면 removed_at 이 남아 다시 채우지 않는다).
-- from_meeting_id 는 지난 1:1 에서 못 다뤄 넘어온 줄의 원래 1:1.
CREATE TABLE meeting_topics (
  id TEXT PRIMARY KEY,
  meeting_id TEXT NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
  section TEXT NOT NULL CHECK (section IN ('member', 'talk')),
  source TEXT NOT NULL CHECK (source IN ('s', 'g', 'j', 'm', 'l')),
  kind TEXT NOT NULL,            -- note | review_waiting | jira_moved | lately
  auto_key TEXT,
  text TEXT NOT NULL,            -- 적은 글, 또는 채운 줄의 제목(PR·이슈 제목)
  ref TEXT,                      -- #412 · APP-231
  place TEXT,                    -- 저장소·프로젝트
  state TEXT,                    -- 채운 때의 PR·이슈 상태
  url TEXT,
  from_meeting_id TEXT REFERENCES meetings(id) ON DELETE SET NULL,
  position INTEGER NOT NULL,
  removed_at TEXT,
  created_at TEXT NOT NULL,
  UNIQUE (meeting_id, auto_key)
);
CREATE INDEX meeting_topics_meeting ON meeting_topics(meeting_id, position);

-- 진행의 안건 체크. item_key: topic:<id> | q:<scenario id> | promise:<id>(⑥).
CREATE TABLE meeting_agenda_checks (
  meeting_id TEXT NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
  item_key TEXT NOT NULL,
  checked_at TEXT NOT NULL,
  PRIMARY KEY (meeting_id, item_key)
);
