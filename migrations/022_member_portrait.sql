-- 022: 성향 표현(2026-12-02, v5 ②). 추가만(표·색인).
-- 팀원 한 사람을 "어떻게 대하면 좋은지"로 묶은 것: 라벨 칩 2~3개, 행동 문장 한 줄, 대하는 법(잘 맞는 것·피할 것),
-- 피드백 주는 법(공개/1:1 · 직설/질문형 · 글/말 + 한 줄 메모), 밀어줄 방향(제목·설명).
-- 초안은 승인된 근거만 aisend(가명 처리)로 보내 만든다(origin = 'ai'). 팀장이 고친 것은 origin = 'lead' 이고
-- '다시 만들기'가 덮어쓰지 않는다. 확신·근거 수는 저장하지 않고 그때그때 성향 축에서 읽는다.

CREATE TABLE member_portraits (
  member_id TEXT PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
  line TEXT NOT NULL DEFAULT '',            -- 행동 문장 한 줄(칩 옆)
  line_origin TEXT CHECK (line_origin IN ('ai', 'lead')),
  line_edited_at TEXT,
  fb_where TEXT NOT NULL DEFAULT '' CHECK (fb_where IN ('', 'public', 'private')),     -- 공개 | 1:1
  fb_how TEXT NOT NULL DEFAULT '' CHECK (fb_how IN ('', 'direct', 'question')),        -- 직설 | 질문형
  fb_medium TEXT NOT NULL DEFAULT '' CHECK (fb_medium IN ('', 'written', 'spoken')),   -- 글 | 말
  fb_note TEXT NOT NULL DEFAULT '',
  fb_evidence_ids TEXT NOT NULL DEFAULT '[]',  -- JSON 배열(evidence.id)
  fb_origin TEXT CHECK (fb_origin IN ('ai', 'lead')),
  fb_edited_at TEXT,
  push_title TEXT NOT NULL DEFAULT '',
  push_body TEXT NOT NULL DEFAULT '',
  push_evidence_ids TEXT NOT NULL DEFAULT '[]',
  push_origin TEXT CHECK (push_origin IN ('ai', 'lead')),
  push_edited_at TEXT,
  drafted_at TEXT,                          -- 마지막 '다시 만들기'
  draft_source TEXT CHECK (draft_source IN ('ai', 'rules')),
  updated_at TEXT NOT NULL
);

-- 라벨 칩(label)·잘 맞는 것(works)·피할 것(avoid) 항목. 축마다 하나의 성향(axes.key, trait).
CREATE TABLE portrait_items (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('label', 'works', 'avoid')),
  axis_key TEXT NOT NULL REFERENCES axes(key),
  text TEXT NOT NULL,
  evidence_ids TEXT NOT NULL DEFAULT '[]',  -- JSON 배열(evidence.id). 팀장이 새로 쓴 항목은 비어 있을 수 있다.
  position INTEGER NOT NULL,
  origin TEXT NOT NULL CHECK (origin IN ('ai', 'lead')),
  edited_at TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX portrait_items_member ON portrait_items(member_id, kind, position);
