-- 033: 출처마다 마지막으로 읽어 온 때를 따로 둔다(2026-12-07). 추가만(칸 4개, 기본 NULL).
-- activity_sync 는 (팀원, 출처)당 한 줄이라 다음 실행이 실패하면 synced_at·error 가 덮여 "마지막으로 읽음"이 사라졌다.
-- <kind>_read_at 은 그 출처를 마지막으로 읽어 온(그 출처의 오류가 없던) 때 — 실패한 실행은 이 값을 건드리지 않는다.
-- 코드 호스트 줄(source 'g')은 github·gitlab·bitbucket, Jira 줄(source 'j')은 jira 만 쓴다.
-- error 는 이제 쉼표로 이은 코드 여러 개일 수 있다(한 실행에서 두 호스트가 함께 실패: "github_auth,gitlab_auth").
ALTER TABLE activity_sync ADD COLUMN github_read_at TEXT;
ALTER TABLE activity_sync ADD COLUMN gitlab_read_at TEXT;
ALTER TABLE activity_sync ADD COLUMN bitbucket_read_at TEXT;
ALTER TABLE activity_sync ADD COLUMN jira_read_at TEXT;

-- 있던 줄: 마지막 실행이 그 출처에서 실패하지 않았으면 그때 읽은 것(예전 화면이 '연결됨'으로 보이던 그대로).
UPDATE activity_sync SET
  github_read_at = CASE WHEN source = 'g' AND COALESCE(error, '') <> 'collector_error' AND COALESCE(error, '') NOT LIKE 'github\_%' ESCAPE '\' THEN synced_at END,
  gitlab_read_at = CASE WHEN source = 'g' AND COALESCE(error, '') <> 'collector_error' AND COALESCE(error, '') NOT LIKE 'gitlab\_%' ESCAPE '\' THEN synced_at END,
  bitbucket_read_at = CASE WHEN source = 'g' AND COALESCE(error, '') <> 'collector_error' AND COALESCE(error, '') NOT LIKE 'bitbucket\_%' ESCAPE '\' THEN synced_at END,
  jira_read_at = CASE WHEN source = 'j' AND COALESCE(error, '') <> 'collector_error' AND COALESCE(error, '') NOT LIKE 'jira\_%' ESCAPE '\' THEN synced_at END;
