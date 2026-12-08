-- 021: 해명(본인 설명·사정)이 붙은 주의할 점(2026-12-01). 추가만(열).
-- 'pending'   = 사정 있음 — 확인 필요. 주의할 점 개수(성향·돌아보기)와 개선 피드백 재료에 넣지 않는다.
-- 'confirmed' = 팀장이 사정을 보고 주의할 점으로 올림. 그때부터 개수에 든다.
-- NULL        = 해명 없음(지금까지와 같음).
ALTER TABLE evidence ADD COLUMN explanation_check TEXT CHECK (explanation_check IN ('pending', 'confirmed'));

-- 이미 승인된 주의할 점 중 추출 검증기가 상황에 본인 설명을 붙인 것(라벨 그대로)은 확인 필요로 돌린다.
UPDATE evidence SET explanation_check = 'pending'
 WHERE polarity = 'caution' AND explanation_check IS NULL
   AND (situation LIKE '%본인 설명: “%' OR situation LIKE '%본인 설명 있음(민감 내용이라 기록에서 확인)%'
        OR situation LIKE '%Their explanation: “%' OR situation LIKE '%They gave an explanation (sensitive — see the record)%');
