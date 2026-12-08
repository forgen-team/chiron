-- 015: 성향 축마다 강점과 주의할 점(약점·위험)을 둘 다 근거로 남긴다(2026-11-27, "행동 근거로만").
-- polarity: strength(강점) | caution(주의할 점). 주의할 점도 관찰된 말·행동 + 근거 등급으로만 쓴다
-- (감정·성격 단정·진단명은 계속 금지 — internal/extract 금지어 검사).
-- 기존 행은 이 구분 없이 뽑혔고 금지어 검사가 부정 표현을 지워 사실상 강점 쪽만 남았으므로 strength 로 채운다.
-- 추가만: 열 두 개. 근거 후보(evidence_candidates)는 payload JSON 의 polarity 로 들고 간다.
ALTER TABLE evidence ADD COLUMN polarity TEXT NOT NULL DEFAULT 'strength' CHECK (polarity IN ('strength', 'caution'));
ALTER TABLE hypotheses ADD COLUMN polarity TEXT NOT NULL DEFAULT 'strength' CHECK (polarity IN ('strength', 'caution'));
