-- 020: 질문 은행 stress_signs-A1 한국어 원문에서 감정 꼬리표("기분이 상하거나 짜증이 나는")를 뺀다. 추가만(값 갱신).
-- 시드 원문 그대로인 행만 바꾼다 — 사용자가 고친 질문, 영어판으로 바뀌어 있는 행은 그대로(seed_lang 과 같은 방식).
-- 영어판 행은 한국어로 돌아갈 때 seed_text 의 새 원문으로 바뀐다.
UPDATE scenarios SET text = '일하면서 유난히 신경이 쓰이는 건 어떤 때예요?'
 WHERE id = 'bank-stress_signs-A1' AND text = '일하면서 기분이 상하거나 짜증이 나는 건 어떤 때예요?';
UPDATE scenarios SET source = '[H16 "What makes you grumpy?" adapted]'
 WHERE id = 'bank-stress_signs-A1' AND source = '[H16 "What makes you grumpy?"]';
