-- 012: 슬랙은 '맥 수집기'로(2026-11-26, 009 의 AI 도구 방식을 대체).
-- 맥에서 도는 `chiron collect slack` 이 Slack 읽기 API(search.messages·users.info)만 불러
-- 그 팀원의 채널 메시지를 올린다. AI 는 슬랙에 손대지 않고, 올라온 원문은 가명 처리(aisend)를 거친 뒤에만 후보 뽑기로 간다.

-- 수집기 연결 토큰: 만들 때 한 번만 보여 주고 여기에는 SHA-256 해시만 둔다. 새로 만들면 이전 것은 폐기된다.
-- 이 토큰은 /v1/collect/slack/targets·/messages 두 경로에서만 쓸 수 있다(나머지는 사용자 세션·이 컴퓨터만).
CREATE TABLE collector_tokens (
  id TEXT PRIMARY KEY,
  token_hash TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  last_used_at TEXT,
  revoked_at TEXT
);

-- 수집기가 보낸 채널 ID(C…/G…). 서버가 DM(D…)을 다시 거르고, 같은 이름의 다른 채널을 구분하는 데 쓴다. 009 행은 NULL.
ALTER TABLE slack_messages ADD COLUMN channel_id TEXT;
