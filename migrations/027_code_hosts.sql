-- 027: 코드 호스트 일반화(2026-12-03). 추가만(칼럼 3개, 색인 2개).
-- 활동 출처 'g' 는 이제 '코드 호스트'(GitHub·GitLab·Bitbucket). 어느 호스트인지는 host 칸에 둔다 — NULL 은 GitHub(026 까지의 줄 그대로).
-- 읽는 것은 여전히 PR/MR 의 번호·제목·상태·시각·링크·저장소와 리뷰 여부뿐(본문·diff·댓글 칸 없음).
ALTER TABLE activity_events ADD COLUMN host TEXT CHECK (host IS NULL OR host IN ('gitlab', 'bitbucket'));

-- 팀원의 GitLab 사용자 이름(소문자)과 Bitbucket 계정(Cloud account_id 또는 Data Center 사용자 slug). 비면 수집기가 이메일로 찾아 본다.
ALTER TABLE members ADD COLUMN gitlab_account TEXT;
ALTER TABLE members ADD COLUMN bitbucket_account TEXT;
CREATE UNIQUE INDEX members_gitlab_account ON members(gitlab_account) WHERE gitlab_account IS NOT NULL;
CREATE UNIQUE INDEX members_bitbucket_account ON members(bitbucket_account) WHERE bitbucket_account IS NOT NULL;
