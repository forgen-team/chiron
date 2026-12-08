-- 019: 캘린더 연동(2026-11-30). 추가만(열·표·색인).
-- 맥 수집기가 사용자의 구글 캘린더(읽기 전용 범위 calendar.events.readonly)에서 1:1 로 보이는 일정만 골라 올린다:
-- 사람 참석자가 정확히 2명(나 + 한 명)이고 그 한 명의 이메일이 팀원과 맞는 일정. 그 밖의 일정은 수집기 밖으로 나가지 않는다.
-- 일정 제목·설명·장소·회의 링크 같은 본문은 받지도 저장하지도 않는다 — 여기에는 일정 id·시작·끝·상대 팀원만.
-- 구글 토큰은 수집기 쪽 파일(0600)에만 있고 서버 DB 에는 두지 않는다.

-- 팀원 ↔ 캘린더 이메일(소문자). 비어 있으면 슬랙 사람 목록(014)의 이메일로 맞춘다.
ALTER TABLE members ADD COLUMN calendar_email TEXT;
CREATE UNIQUE INDEX members_calendar_email ON members(calendar_email) WHERE calendar_email IS NOT NULL;

-- 1:1 일정(메타데이터만). 수집기가 보낸 기간 안에서 다시 오지 않은 일정(취소·이동·참석자 변경)은 지운다.
CREATE TABLE calendar_events (
  event_id TEXT PRIMARY KEY,             -- 구글 일정 id(반복 일정은 회차 id)
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  start_at TEXT NOT NULL,                -- RFC3339 UTC
  end_at TEXT NOT NULL,
  -- 이 일정을 붙인 준비 중 면담(planned). 기록하면 그 면담은 held 가 되고 이 일정은 '지난 것'이 된다.
  meeting_id TEXT REFERENCES meetings(id) ON DELETE SET NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX calendar_events_member ON calendar_events(member_id, start_at);
CREATE INDEX calendar_events_meeting ON calendar_events(meeting_id);

-- 캘린더가 면담 날짜(scheduled_at)에 마지막으로 쓴 값. scheduled_at 이 이 값과 다르면 사람이 정한 날짜라 캘린더가 바꾸지 않는다.
ALTER TABLE meetings ADD COLUMN calendar_day TEXT;
