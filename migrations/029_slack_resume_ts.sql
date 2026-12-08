-- 029: 슬랙 이어 받기 지점을 시각(ts)까지(2026-12-03). 추가만(칸 1개).
-- read_before 는 날짜라 그 날을 다시 읽으면 이미 받은 글이 한 실행의 상한(200)을 채웠다.
-- read_before_ts 는 이 범위에서 지금까지 읽은 가장 오래된 글의 시각: 수집기가 그와 같거나 더 최근 글은 세지 않고 건너뛴다.
ALTER TABLE slack_resume ADD COLUMN read_before_ts TEXT;
