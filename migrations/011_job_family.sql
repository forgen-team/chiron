-- 011: 팀원 직군(2026-11-26).
-- 배분·속도(§5-5)는 개발 직군(dev)만 다룬다. 디자인·기획·CX·기타는 이해·면담·연습·신호·상태에만 쓰이고
-- 배분 후보·일 기록 담당자·가용 시간·D2 점검·팀 이력 풀링에서 빠진다.
-- 기존 팀원은 [추정] dev 로 채우지 않고 NULL(미정)로 둔다: 미정도 배분 대상이 아니다(사용자가 직군을 골라야 들어온다).
ALTER TABLE members ADD COLUMN job_family TEXT CHECK (job_family IN ('dev', 'design', 'pm', 'cx', 'other'));
