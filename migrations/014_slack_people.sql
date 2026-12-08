-- 014: 팀원 추가를 '슬랙 사용자 검색'으로, 기본 추천은 최근 90일 '서로 부른 횟수'로(2026-11-27).
-- 추가만: 표 2개와 색인. 맥 수집기(`chiron collect slack`)가 users.list 로 읽은 워크스페이스 사람(봇·삭제·게스트·나 제외)과
-- search.messages 로 센 횟수를 올린다. 메시지 본문은 수집기 메모리에서만 세고 버린다 — 여기에는 상대 ID·방향·횟수·기간만.

-- 슬랙 사용자 목록(팀원 추가 화면의 검색 대상). 수집기가 다시 올릴 때마다 통째로 바뀌는 캐시라 내보내기에서 뺀다.
CREATE TABLE slack_people (
  id TEXT PRIMARY KEY,                   -- 슬랙 사용자 ID(U…/W…)
  name TEXT NOT NULL,                    -- 실명(profile.real_name, 없으면 핸들)
  display_name TEXT,                     -- 표시명
  title TEXT,                            -- 직함(고르면 역할 기본값)
  email TEXT,                            -- users:read.email 범위가 있을 때만
  image_url TEXT,                        -- 프로필 사진(https)
  run_id TEXT NOT NULL,                  -- 마지막으로 본 수집 회차(끝까지 받은 회차에 없던 사람은 지운다)
  updated_at TEXT NOT NULL
);
CREATE INDEX slack_people_name ON slack_people(name);

-- 서로 부른 횟수(추천 화면에서만 쓴다 — 팀원 화면·오늘·셸 카드·내보내기에는 내지 않는다).
-- out = 내가 부름(<@그 사람> 이 든 내 메시지), in = 나를 부름(<@나> 가 든 그 사람 메시지). 채널 글만(DM·그룹 DM·봇 제외).
CREATE TABLE slack_mentions (
  slack_user_id TEXT NOT NULL,
  direction TEXT NOT NULL CHECK (direction IN ('out', 'in')),
  times INTEGER NOT NULL CHECK (times > 0),
  since TEXT NOT NULL,                   -- 센 기간 YYYY-MM-DD ~
  until TEXT NOT NULL,                   -- ~ YYYY-MM-DD
  updated_at TEXT NOT NULL,
  PRIMARY KEY (slack_user_id, direction)
);
