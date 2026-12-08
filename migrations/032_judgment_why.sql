-- 032: 판단마다 '왜' 한 줄과 그 판단에 쓴 원문(설계 결정 21, 2026-12-03). 추가만(칸 6개·색인 1개).
-- 대하는 법·6축 요약·피드백 칩·이번 주 '이렇게'·요즘 변화 밑에 '왜: <관찰된 행동> N번 (날짜)'를 두고,
-- 누르면 그 판단에 쓴 슬랙 원문만 펼친다. 근거 1~2개뿐인 판단은 '더 지켜볼 것'으로 접는다.

-- 근거가 나온 슬랙 메시지 하나(인용이 든 글). 근거의 source_id 는 pull 이라 원문 글 하나로 가려면 따로 적는다.
-- 비어 있으면 읽을 때 pull 의 메시지에서 인용으로 찾아 채운다.
ALTER TABLE evidence ADD COLUMN slack_message_id TEXT;
CREATE INDEX evidence_slack_message ON evidence(slack_message_id);

-- 대하는 법 항목의 '왜': 관찰된 행동 한 구절(예: "진행 전 확인을 먼저 요청한 일"). 근거는 evidence_ids.
ALTER TABLE portrait_items ADD COLUMN why TEXT NOT NULL DEFAULT '';

-- 피드백 칩(공개/1:1·직설/질문형·글/말)마다 왜와 근거: {"where":{"why":"…","evidenceIds":[…]},"how":…,"medium":…}.
ALTER TABLE member_portraits ADD COLUMN fb_basis TEXT NOT NULL DEFAULT '{}';

-- 6축 요약: 축마다 그 축 근거 전체로 쓴 문장과 왜·근거 [{"axisKey","text","why","evidenceIds"}].
ALTER TABLE member_portraits ADD COLUMN traits TEXT NOT NULL DEFAULT '[]';

-- 밀어줄 방향의 '왜'(관찰된 행동 한 구절). 근거는 push_evidence_ids.
ALTER TABLE member_portraits ADD COLUMN push_why TEXT NOT NULL DEFAULT '';

-- 초안을 만든 계약(chiron.portrait.v2 …). 옛 계약으로 만든 AI 초안은 한 번 다시 만든다.
ALTER TABLE member_portraits ADD COLUMN contract TEXT;
