-- 031: 코드 호스트 읽는 범위와 팀원 계정을 목록에서 고르기(2026-12-03).
-- 추가만: 표 2개. 맥 수집기가 그 호스트의 토큰으로 볼 수 있는 조직·그룹·워크스페이스(owner), 저장소(repo),
-- 그 owner 의 구성원 계정(account)을 올린다. 이름·경로·계정 ID 만 — PR·이슈·본문은 여기에 없다.
-- 수집기가 다시 올릴 때마다 통째로 바뀌는 캐시라 내보내기에서 뺀다.

CREATE TABLE code_host_catalog (
  kind TEXT NOT NULL CHECK (kind IN ('github', 'gitlab', 'bitbucket')),
  host TEXT NOT NULL DEFAULT '',          -- '' = 클라우드, 아니면 셀프호스트 호스트 이름
  item TEXT NOT NULL CHECK (item IN ('owner', 'repo', 'account')),
  path TEXT NOT NULL,                     -- owner: 조직·그룹 경로·워크스페이스 / repo: 저장소 경로 / account: 계정 ID(로그인·username·account_id)
  login TEXT,                             -- account 만: 화면에 보이는 핸들(Bitbucket Cloud 의 nickname 등)
  name TEXT,                              -- 사람·그룹의 표시 이름
  updated_at TEXT NOT NULL,
  PRIMARY KEY (kind, host, item, path)
);

-- 호스트별 목록 읽기 요청과 결과. requested_at > synced_at(또는 synced_at 없음)이면 수집기가 다음 확인 때 읽는다.
CREATE TABLE code_host_catalog_sync (
  kind TEXT NOT NULL CHECK (kind IN ('github', 'gitlab', 'bitbucket')),
  host TEXT NOT NULL DEFAULT '',
  requested_at TEXT NOT NULL,
  synced_at TEXT,
  error TEXT,                             -- gitlab_auth 같은 짧은 코드, 성공하면 NULL
  truncated INTEGER NOT NULL DEFAULT 0,   -- 한도에 걸려 일부만 올림
  PRIMARY KEY (kind, host)
);
