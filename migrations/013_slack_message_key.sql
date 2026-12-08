-- chiron:foreign_keys=off
-- 013: 슬랙 메시지 중복 기준을 (channel, ts) → (member_id, channel_id, ts) 로(보안 검토 L6).
-- 009 의 UNIQUE(channel, ts) 는 채널 '이름' 기준이라 이름이 같은 다른 채널, 같은 메시지를 다른 팀원 몫으로
-- 받을 때 조용히 버려졌다. 012 이전 행은 channel_id 가 없으므로 채널 이름을 그대로 채운다
-- (옛 기준과 같은 값이라 옛 행끼리 충돌하지 않고, 새 행의 C…/G… ID 와도 겹치지 않는다).
-- SQLite 는 UNIQUE 를 바꾸려면 표를 다시 만들어야 한다(12단계 절차, 외래 키 끈 채 → 커밋 후 foreign_key_check).
-- judgment_findings.slack_message_id 는 이름으로 이 표를 가리키므로 새 표로 그대로 이어진다.
CREATE TABLE slack_messages_new (
  id TEXT PRIMARY KEY,
  member_id TEXT NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  pull_id TEXT NOT NULL REFERENCES slack_pulls(id) ON DELETE CASCADE,
  channel TEXT NOT NULL,                 -- 채널 이름(화면 '슬랙 #채널')
  channel_id TEXT NOT NULL,              -- C…/G…(012 이전 행은 채널 이름)
  ts TEXT NOT NULL,
  permalink TEXT NOT NULL,
  text TEXT,                             -- NULL = 보존 정책으로 지움
  posted_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (member_id, channel_id, ts)
);
INSERT INTO slack_messages_new (id, member_id, pull_id, channel, channel_id, ts, permalink, text, posted_at, created_at)
  SELECT id, member_id, pull_id, channel, COALESCE(NULLIF(channel_id, ''), channel), ts, permalink, text, posted_at, created_at FROM slack_messages;
DROP TABLE slack_messages;
ALTER TABLE slack_messages_new RENAME TO slack_messages;
CREATE INDEX slack_messages_pull ON slack_messages(pull_id, posted_at);
