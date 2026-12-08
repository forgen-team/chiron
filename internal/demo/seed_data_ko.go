package demo

import "github.com/forgen-team/chiron/internal/store"

// The Korean example team (CHIRON_LANG=ko, the Korean setting). The English
// team in seed_data_en.go tells the same story with English names and notes.
var datasetKO = dataset{
	members: []memberSpec{
		{"minsu", "김민수", "백엔드 개발", store.JobDev, 14, 5},
		{"seoyeon", "이서연", "프런트엔드 개발", store.JobDev, 14, 5},
		{"jihoon", "박지훈", "디자인", store.JobDesign, 14, 6},
		{"yuna", "최유나", "CX", store.JobCX, 21, 5},
	},
	past:      pastMeetingsKO,
	open:      openMeetingsKO,
	checks:    stateCheckSpecsKO,
	workTypes: []string{"기능 개발", "버그 수정", "코드 리뷰"},
	work:      workSpecsKO,
	practice: practiceSpec{
		situation:  "이번 스프린트에서 로그인 화면의 범위를 줄이자고 말해야 한다",
		prediction: "이유를 먼저 묻고, 줄이는 범위는 일부만 받아들일 것 같다",
		branches: []branchSpec{
			{summary: "이유를 먼저 설명하고 나서 수정안을 낸다", reply: "그 부분은 이유가 있어서 그렇게 했어요. 그래도 어느 범위까지 줄일 수 있을지 같이 볼게요.",
				axis: "feedback", statement: "지적을 받으면 이유를 먼저 설명한 뒤 수정한다"},
			{summary: "완료 기준을 다시 적어 달라고 요청한다", reply: "줄이는 범위가 정해지면 완료 기준을 같이 적어 주실 수 있어요?",
				axis: "intake", statement: "완료 기준이 적힌 과제는 질문 없이 바로 시작한다"},
			{summary: "오후에 정리해서 답하겠다고 말한다", reply: "일정은 오후까지 정리해서 말씀드릴게요.",
				axis: "blocked", statement: "막힌 일은 반나절 안에 공유한다고 미리 말한다"},
			{summary: "일정 부담을 먼저 말하지 않고 알겠다고만 한다", reply: "네, 알겠습니다."},
		},
		outcome: "이유를 먼저 말한 뒤 수정안을 냈고, 줄이는 범위는 절반만 받아들였다",
	},
}

// 지난 면담 — 승인한 근거가 나온 곳(기록 끝). 6 성향 축 모두에 강점·주의할 점이 하나 이상 있다.
var pastMeetingsKO = []meetingSpec{
	{member: "minsu", label: "k1", daysAgo: 35, extracted: true, recorded: true,
		note: `결제 모듈 리팩터링을 어떻게 끝냈는지 물었다. 혼자 이틀을 붙잡고 끝냈고, 끝나고 변경 이유와 되돌리는 방법을 문서로 남겼다고 했다.
막힌 일이 생기면 어떻게 하느냐고 물었더니 "반나절은 혼자 해 보고, 그래도 안 되면 그때 물어봐요"라고 말했다.
리뷰 코멘트가 많이 달리면 어떠냐고 물었더니 "글로 받아서 정리해서 답하는 게 편해요"라고 했다.
범위가 열린 과제를 줬을 때 이틀 동안 질문 없이 혼자 정리하다가 사흘째 아침에 질문 목록을 보냈다.
급한 일은 메신저보다 전화가 낫다고 했다. "급하면 그냥 전화 주세요"라고 말했다.
요즘 일이 어떤지 묻자 "이번 달은 여유 있는 편이에요"라고 답했다.`,
		approve: []evSpec{
			{axis: "intake", polarity: caution, mode: "did", grade: "G1", situation: "범위가 열린 과제를 받았을 때",
				quote:    "범위가 열린 과제를 줬을 때 이틀 동안 질문 없이 혼자 정리하다가 사흘째 아침에 질문 목록을 보냈다",
				behavior: "범위가 열린 과제는 이틀간 질문 없이 정리하다가 사흘째에 질문을 보냄",
				hyp:      "범위가 열린 과제를 받으면 이틀 정도 혼자 정리한 뒤에 질문한다"},
			{axis: "blocked", polarity: caution, mode: "said", grade: "G2",
				quote:    "반나절은 혼자 해 보고, 그래도 안 되면 그때 물어봐요",
				behavior: "막히면 반나절은 혼자 해 본 뒤에 묻는다고 말함",
				hyp:      "막힌 일은 반나절 혼자 붙잡은 뒤에 묻는다"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G2",
				quote:    "글로 받아서 정리해서 답하는 게 편해요",
				behavior: "리뷰 코멘트는 글로 받아 정리해서 답하는 쪽을 택함",
				hyp:      "리뷰 코멘트는 글로 받아 정리한 뒤 답한다"},
			{axis: "channel", polarity: strength, mode: "said", grade: "G4",
				quote:    "급하면 그냥 전화 주세요",
				behavior: "급한 일은 전화로 연락받기를 원한다고 말함",
				hyp:      "급한 일은 메신저보다 전화로 연락받기를 바란다"},
		}},
	{member: "seoyeon", label: "s1", daysAgo: 28, extracted: true, recorded: true,
		note: `릴리스 전날 일정이 빠듯했는데 일정 이야기를 먼저 꺼내지 않았다. 내가 물어보니 "사실 어제부터 부담됐어요"라고 했다.
스탠드업에서 "오늘은 로그인 화면 마무리하고, 막히면 오후에 말씀드릴게요"라고 말했다.
새 과제를 줄 때 완료 기준을 같이 적어 줬더니 첫 질문 없이 바로 시작했다.
부담이 클 때 어떤 도움이 되느냐고 물었더니 "우선순위만 같이 정리해 주면 훨씬 나아요"라고 했다.`,
		approve: []evSpec{
			{axis: "stress_signs", polarity: caution, mode: "did", grade: "G1", situation: "릴리스 전날",
				quote:    "일정이 빠듯했는데 일정 이야기를 먼저 꺼내지 않았다",
				behavior: "일정이 빠듯해도 먼저 말하지 않고, 물으면 답함",
				hyp:      "일정 부담이 커도 먼저 말하지 않고 물으면 말한다"},
			{axis: "blocked", polarity: strength, mode: "said", grade: "G2",
				quote:    "막히면 오후에 말씀드릴게요",
				behavior: "막히면 오후에 공유하겠다고 미리 말함",
				hyp:      "막힌 일은 반나절 안에 공유한다고 미리 말한다"},
			{axis: "intake", polarity: strength, mode: "did", grade: "G1",
				quote:    "완료 기준을 같이 적어 줬더니 첫 질문 없이 바로 시작했다",
				behavior: "완료 기준이 적힌 과제는 질문 없이 바로 시작함",
				hyp:      "완료 기준이 적힌 과제는 질문 없이 바로 시작한다"},
			{axis: "stress_signs", polarity: strength, mode: "said", grade: "G4",
				quote:    "우선순위만 같이 정리해 주면 훨씬 나아요",
				behavior: "부담이 클 때 우선순위를 같이 정리하면 도움이 된다고 말함",
				hyp:      "부담이 클 때 우선순위를 같이 정리하면 도움이 된다"},
		}},
	{member: "seoyeon", label: "s2", daysAgo: 14, extracted: true, recorded: true,
		note: `디자인 리뷰에서 지적을 받자 "그 부분은 이유가 있어서 그렇게 했어요"라고 먼저 설명하고 나서 수정했다.
다음 날 아침 슬랙에 수정한 내용을 정리해서 올렸다.
지난주 리뷰 코멘트 5개 중 2개는 사흘 뒤에 답을 달았다.
요즘 어떤 일이 힘이 되느냐고 물었더니 "내가 만든 화면을 팀에서 쓰는 걸 볼 때요"라고 말했다.
새 화면 이야기를 할 때는 말이 빨라지고 먼저 화면을 열어 보여 줬다.`,
		approve: []evSpec{
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1", situation: "디자인 리뷰에서 지적을 받았을 때",
				quote:    `"그 부분은 이유가 있어서 그렇게 했어요"라고 먼저 설명하고 나서 수정했다`,
				behavior: "지적을 받으면 이유를 먼저 설명한 뒤 수정함",
				hyp:      "지적을 받으면 이유를 먼저 설명한 뒤 수정한다"},
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1",
				quote:    "다음 날 아침 슬랙에 수정한 내용을 정리해서 올렸다",
				behavior: "받은 지적은 다음 날 아침 수정 내용을 정리해 공유함",
				hyp:      "받은 지적은 다음 날 정리해서 공유한다"},
			{axis: "feedback", polarity: caution, mode: "did", grade: "G1",
				quote:    "지난주 리뷰 코멘트 5개 중 2개는 사흘 뒤에 답을 달았다",
				behavior: "리뷰 코멘트 5개 중 2개에 사흘 뒤 답함(지난주)",
				hyp:      "리뷰 코멘트가 여러 개 오면 일부는 답이 며칠 늦어진다"},
			{axis: "motivation_drivers", polarity: strength, mode: "said", grade: "G4",
				quote:    "내가 만든 화면을 팀에서 쓰는 걸 볼 때요",
				behavior: "자신이 만든 화면이 팀에서 쓰이는 것을 볼 때 힘이 난다고 말함",
				hyp:      "만든 결과가 팀에서 쓰이는 것을 볼 때 힘이 난다고 말한다"},
		}},
	{member: "jihoon", label: "p0", daysAgo: 40, extracted: true, recorded: true,
		note: `요즘 일이 어떤지 물었다. "같은 아이콘 정리만 계속하면 지루해져요"라고 말했다.
사용자 인터뷰에서 나온 말을 시안에 반영했을 때가 제일 보람 있었다고 했다.
금요일 저녁 일곱 시에 보낸 급한 요청에 월요일 오전 열 시에야 답이 왔다.`,
		approve: []evSpec{
			{axis: "motivation_drivers", polarity: caution, mode: "said", grade: "G2",
				quote:    "같은 아이콘 정리만 계속하면 지루해져요",
				behavior: "같은 종류의 정리 작업이 이어지면 지루하다고 말함",
				hyp:      "같은 종류의 작업이 이어지면 지루하다고 말한다"},
			{axis: "motivation_drivers", polarity: strength, mode: "said", grade: "G2",
				quote:    "사용자 인터뷰에서 나온 말을 시안에 반영했을 때가 제일 보람 있었다",
				behavior: "인터뷰에서 나온 말이 시안에 반영될 때 보람이 있다고 말함",
				hyp:      "인터뷰에서 나온 말이 시안에 반영될 때 보람 있다고 말한다"},
			{axis: "channel", polarity: caution, mode: "did", grade: "G1", situation: "퇴근 뒤 급한 요청을 보냈을 때",
				quote:    "금요일 저녁 일곱 시에 보낸 급한 요청에 월요일 오전 열 시에야 답이 왔다",
				behavior: "퇴근 뒤 온 급한 요청에는 다음 업무일 오전에 답함",
				hyp:      "퇴근 뒤 온 요청에는 다음 업무일 오전에 답한다"},
		}},
	{member: "yuna", label: "c1", daysAgo: 21, extracted: true, recorded: true,
		note: `고객 불만이 몰린 주에는 슬랙 채널을 계속 열어 두고 답을 달았다고 했다.
힘든 주였느냐고 물었더니 "점심을 거른 날이 며칠 있었어요"라고 말했다.
새 응대 가이드를 받으면 어떻게 하느냐고 물었더니 "예시 답변 세 개만 먼저 주세요"라고 했다.`,
		approve: []evSpec{
			{axis: "stress_signs", polarity: caution, mode: "said", grade: "G2", situation: "고객 불만이 몰린 주",
				quote:    "점심을 거른 날이 며칠 있었어요",
				behavior: "고객 불만이 몰린 주에 점심을 거른 날이 있었다고 말함",
				hyp:      "고객 불만이 몰리는 주에는 식사를 거르며 일한다고 말한다"},
			{axis: "intake", polarity: strength, mode: "said", grade: "G2",
				quote:    "예시 답변 세 개만 먼저 주세요",
				behavior: "새 가이드를 받으면 예시 답변을 먼저 요청함",
				hyp:      "새 응대 가이드를 받으면 예시 답변부터 요청한다"},
			{axis: "channel", polarity: strength, mode: "said", grade: "G2", situation: "고객 불만이 몰린 주",
				quote:    "슬랙 채널을 계속 열어 두고 답을 달았다고 했다",
				behavior: "고객 불만이 몰린 주에 슬랙 채널을 열어 두고 답을 달았다고 말함",
				hyp:      "고객 불만이 몰리는 주에는 슬랙 채널에서 바로 답한다"},
		}},
	// 같은 모습을 다시 본 뒤의 1:1: 성향 라벨이 붙은 축은 근거가 셋 이상이라 6축 카드가 '근거가 아직 적어요'가 아니다.
	{member: "minsu", label: "k3", daysAgo: 21, extracted: true, recorded: true,
		note: `범위가 열린 내보내기 과제를 맡고 처음 이틀은 혼자 정리했고, 질문은 사흘째 아침에 한 번에 목록으로 왔다.
불안정한 테스트에서 막혔을 때 "오전은 혼자 붙잡아 보고 나서 물었어요"라고 말했다.
재시도 변경 리뷰에서 "코멘트로 남겨 주시면 정리해서 오늘 밤에 답할게요"라고 했다.`,
		approve: []evSpec{
			{axis: "intake", polarity: caution, mode: "did", grade: "G1", situation: "범위가 열린 과제를 받았을 때",
				quote:    "처음 이틀은 혼자 정리했고, 질문은 사흘째 아침에 한 번에 목록으로 왔다",
				behavior: "범위가 열린 과제를 이틀간 혼자 정리한 뒤 사흘째 아침에 질문을 한 번에 보냄",
				joins:    "범위가 열린 과제를 받으면 이틀 정도 혼자 정리한 뒤에 질문한다"},
			{axis: "blocked", polarity: caution, mode: "said", grade: "G2",
				quote:    "오전은 혼자 붙잡아 보고 나서 물었어요",
				behavior: "막힌 테스트를 오전 동안 혼자 붙잡은 뒤에 물었다고 말함",
				joins:    "막힌 일은 반나절 혼자 붙잡은 뒤에 묻는다"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G2",
				quote:    "코멘트로 남겨 주시면 정리해서 오늘 밤에 답할게요",
				behavior: "리뷰 지적을 글 코멘트로 받아 정리한 뒤 답하겠다고 말함",
				joins:    "리뷰 코멘트는 글로 받아 정리한 뒤 답한다"},
		}},
	{member: "minsu", label: "k4", daysAgo: 10, extracted: true, recorded: true,
		note: `범위가 열린 알림 정리 일을 맡고 첫 질문 전까지 이틀을 혼자 정리했다.
배포 스크립트가 깨졌을 때 오후까지 혼자 해 보다가 채널에 물었다.
배치 설계 리뷰 때 "지적은 글로 먼저 보내 주시면 답을 정리해 올게요"라고 했다.`,
		approve: []evSpec{
			{axis: "intake", polarity: caution, mode: "did", grade: "G1", situation: "범위가 열린 과제를 받았을 때",
				quote:    "첫 질문 전까지 이틀을 혼자 정리했다",
				behavior: "범위가 열린 일을 첫 질문 전까지 이틀간 혼자 정리함",
				joins:    "범위가 열린 과제를 받으면 이틀 정도 혼자 정리한 뒤에 질문한다"},
			{axis: "blocked", polarity: caution, mode: "did", grade: "G1",
				quote:    "오후까지 혼자 해 보다가 채널에 물었다",
				behavior: "막힌 일을 오후까지 혼자 해 본 뒤 채널에 물음",
				joins:    "막힌 일은 반나절 혼자 붙잡은 뒤에 묻는다"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G2",
				quote:    "지적은 글로 먼저 보내 주시면 답을 정리해 올게요",
				behavior: "리뷰 지적을 글로 먼저 받아 답을 정리하겠다고 말함",
				joins:    "리뷰 코멘트는 글로 받아 정리한 뒤 답한다"},
		}},
	{member: "seoyeon", label: "s3", daysAgo: 10, extracted: true, recorded: true,
		note: `월요일 스탠드업에서 "결제 폼에서 막히면 점심 전에 말씀드릴게요"라고 말했다.
QA 가 버튼 간격을 지적하자 그 간격으로 둔 이유를 먼저 말하고 나서 고쳤다.`,
		approve: []evSpec{
			{axis: "blocked", polarity: strength, mode: "said", grade: "G2",
				quote:    "결제 폼에서 막히면 점심 전에 말씀드릴게요",
				behavior: "막히면 점심 전에 공유하겠다고 미리 말함",
				joins:    "막힌 일은 반나절 안에 공유한다고 미리 말한다"},
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1",
				quote:    "그 간격으로 둔 이유를 먼저 말하고 나서 고쳤다",
				behavior: "간격을 지적받자 이유를 먼저 설명한 뒤 고침",
				joins:    "지적을 받으면 이유를 먼저 설명한 뒤 수정한다"},
		}},
	{member: "seoyeon", label: "s4", daysAgo: 6, extracted: true, recorded: true,
		note: `날짜 선택기 작업을 시작한 날 오전 열한 시에 "날짜 선택기에서 막혀서 지금 공유드려요"라고 말했다.
문구 리뷰에서 그 표현을 고른 이유를 먼저 설명하고 나서 고친 안을 받아들였다.`,
		approve: []evSpec{
			{axis: "blocked", polarity: strength, mode: "did", grade: "G1",
				quote:    "날짜 선택기에서 막혀서 지금 공유드려요",
				behavior: "작업을 시작한 날 오전에 막힌 것을 바로 공유함",
				joins:    "막힌 일은 반나절 안에 공유한다고 미리 말한다"},
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1",
				quote:    "그 표현을 고른 이유를 먼저 설명하고 나서 고친 안을 받아들였다",
				behavior: "문구 지적에 이유를 먼저 설명한 뒤 고친 안을 받아들임",
				joins:    "지적을 받으면 이유를 먼저 설명한 뒤 수정한다"},
		}},
	{member: "jihoon", label: "p2", daysAgo: 26, extracted: true, recorded: true,
		note: `"같은 아이콘 정리를 또 하면 한 주가 길게 느껴져요"라고 말했다.
화요일 저녁 여덟 시에 보낸 요청에 다음 날 오전 아홉 시 반에 답이 왔다.`,
		approve: []evSpec{
			{axis: "motivation_drivers", polarity: caution, mode: "said", grade: "G2",
				quote:    "같은 아이콘 정리를 또 하면 한 주가 길게 느껴져요",
				behavior: "같은 정리 작업을 또 하면 한 주가 길게 느껴진다고 말함",
				joins:    "같은 종류의 작업이 이어지면 지루하다고 말한다"},
			{axis: "channel", polarity: caution, mode: "did", grade: "G1", situation: "퇴근 뒤 요청을 보냈을 때",
				quote:    "화요일 저녁 여덟 시에 보낸 요청에 다음 날 오전 아홉 시 반에 답이 왔다",
				behavior: "퇴근 뒤 온 요청에 다음 날 오전에 답함",
				joins:    "퇴근 뒤 온 요청에는 다음 업무일 오전에 답한다"},
		}},
	{member: "jihoon", label: "p3", daysAgo: 12, extracted: true, recorded: true,
		note: `간격 토큰 정리를 묻자 "같은 토큰 수정을 3주째 하니까 지루해요"라고 말했다.
목요일 저녁 일곱 시 넘어 남긴 질문에 금요일 오전 열 시에 답이 왔다.`,
		approve: []evSpec{
			{axis: "motivation_drivers", polarity: caution, mode: "said", grade: "G2",
				quote:    "같은 토큰 수정을 3주째 하니까 지루해요",
				behavior: "같은 토큰 수정을 3주째 하니 지루하다고 말함",
				joins:    "같은 종류의 작업이 이어지면 지루하다고 말한다"},
			{axis: "channel", polarity: caution, mode: "did", grade: "G1", situation: "퇴근 뒤 요청을 보냈을 때",
				quote:    "목요일 저녁 일곱 시 넘어 남긴 질문에 금요일 오전 열 시에 답이 왔다",
				behavior: "퇴근 뒤 남긴 질문에 다음 날 오전에 답함",
				joins:    "퇴근 뒤 온 요청에는 다음 업무일 오전에 답한다"},
		}},
	{member: "yuna", label: "c2", daysAgo: 14, extracted: true, recorded: true,
		note: `환불 가이드가 바뀌었을 때 "시작 전에 예시 답변 두 개만 볼 수 있을까요?"라고 물었다.
장애로 불만이 몰린 날 오전에는 응대 슬랙 채널에 머물면서 스레드마다 거기서 답을 달았다.`,
		approve: []evSpec{
			{axis: "intake", polarity: strength, mode: "said", grade: "G2",
				quote:    "시작 전에 예시 답변 두 개만 볼 수 있을까요?",
				behavior: "가이드가 바뀌자 예시 답변을 먼저 요청함",
				joins:    "새 응대 가이드를 받으면 예시 답변부터 요청한다"},
			{axis: "channel", polarity: strength, mode: "did", grade: "G1", situation: "불만이 몰린 날 오전",
				quote:    "응대 슬랙 채널에 머물면서 스레드마다 거기서 답을 달았다",
				behavior: "응대 슬랙 채널에 머물며 스레드마다 거기서 답함",
				joins:    "고객 불만이 몰리는 주에는 슬랙 채널에서 바로 답한다"},
		}},
	{member: "yuna", label: "c3", daysAgo: 7, extracted: true, recorded: true,
		note: `새 배송 가이드를 받고 "예시 답변 몇 개 보내 주시면 거기서 시작할게요"라고 했다.
배송 지연 불만이 몰린 주에 고객에게 슬랙 채널에서 바로 답했다.`,
		approve: []evSpec{
			{axis: "intake", polarity: strength, mode: "said", grade: "G2",
				quote:    "예시 답변 몇 개 보내 주시면 거기서 시작할게요",
				behavior: "새 가이드를 받고 예시 답변을 먼저 요청함",
				joins:    "새 응대 가이드를 받으면 예시 답변부터 요청한다"},
			{axis: "channel", polarity: strength, mode: "did", grade: "G1", situation: "배송 지연 불만이 몰린 주",
				quote:    "고객에게 슬랙 채널에서 바로 답했다",
				behavior: "불만이 몰린 주에 고객에게 슬랙 채널에서 바로 답함",
				joins:    "고객 불만이 몰리는 주에는 슬랙 채널에서 바로 답한다"},
		}},
}

// 열린 단계 — 후보 확인(민수), 기록(지훈). 준비(서연)는 위 면담 뒤에 ReselectPrep 으로 만든다.
var openMeetingsKO = []meetingSpec{
	{member: "minsu", label: "k2", daysAgo: 3, extracted: true,
		note: `이번 분기 목표를 같이 봤다. 결제 모듈 다음으로 정산 배치를 맡고 싶다고 먼저 말했다.
배포 직전에 장애 알림이 와서 같이 확인했는데, 채널에 알리지 않고 "일단 제가 먼저 볼게요"라며 혼자 로그를 열어 봤다. 한 시간 뒤에야 채널에 상황을 올렸다.
코드 리뷰는 어떻게 보는 게 좋으냐고 물었더니 "리뷰는 아침에 한꺼번에 보는 게 좋아요"라고 했다.
요즘 야근이 이어져서 힘들다고 직접 말했다.`,
		pending: []evSpec{
			{axis: "blocked", polarity: caution, mode: "did", grade: "G1", situation: "장애 알림이 왔을 때",
				quote:    `채널에 알리지 않고 "일단 제가 먼저 볼게요"라며 혼자 로그를 열어 봤다`,
				behavior: "장애 알림이 와도 채널에 알리지 않고 혼자 로그를 확인함",
				joins:    "막힌 일은 반나절 혼자 붙잡은 뒤에 묻는다"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G4",
				quote:    "리뷰는 아침에 한꺼번에 보는 게 좋아요",
				behavior: "코드 리뷰는 아침에 모아서 보기를 원한다고 말함",
				hyp:      "코드 리뷰는 아침에 한꺼번에 본다"},
			{axis: "motivation_drivers", polarity: strength, mode: "said", grade: "G2",
				quote:    "결제 모듈 다음으로 정산 배치를 맡고 싶다고 먼저 말했다",
				behavior: "다음에 맡고 싶은 일을 먼저 말함",
				hyp:      "다음에 맡고 싶은 일을 먼저 꺼내 말한다"},
		},
		states: []stateCandSpec{{axis: "st_stress", quote: "요즘 야근이 이어져서 힘들다고 직접 말했다", kind: "self_report"}}},
	{member: "jihoon", label: "p1", daysAgo: 2,
		note: `시안 공유를 이번 주 목요일로 잡았다. 개발과 맞출 항목은 아직 정리되지 않았다고 했다.
"이번 주만 넘기면 괜찮아요"라고 말했다. 요즘 야근이 이어졌다.
새 컴포넌트 요청이 한꺼번에 세 개 들어와서 우선순위는 내가 정해 줬다.`},
}

var stateCheckSpecsKO = []checkSpec{
	{member: "minsu", meeting: "k1", axis: "st_stress", level: 2, daysAgo: 35, mode: "said", note: `"이번 달은 여유 있는 편이에요"라고 답함`},
	{member: "seoyeon", meeting: "s2", axis: "st_motivation", level: 4, daysAgo: 14, mode: "did", note: "새 화면 이야기를 할 때 말이 빨라지고 먼저 화면을 열어 보여 줌"},
	{member: "seoyeon", axis: "st_energy", level: 3, daysAgo: 7, mode: "did", note: "스탠드업에서 평소와 같은 속도로 진행함"},
	{member: "yuna", meeting: "c1", axis: "st_stress", level: 4, daysAgo: 21, mode: "said", note: "점심을 거른 날이 며칠 있었다고 말함"},
}

var workSpecsKO = []workSpec{
	{member: "minsu", typ: "기능 개발", title: "결제 모듈 리팩터링", status: store.WorkDone, estimate: 12, by: "me", startedAgo: 45, finishedAgo: 38, actual: 14},
	{member: "minsu", typ: "기능 개발", title: "정산 배치 설계 문서", status: store.WorkDone, estimate: 6, by: "member", startedAgo: 30, finishedAgo: 27, actual: 5},
	{member: "minsu", typ: "버그 수정", title: "쿠폰 중복 적용 버그", status: store.WorkDone, estimate: 3, by: "me", startedAgo: 20, finishedAgo: 19, actual: 4},
	{member: "minsu", typ: "기능 개발", title: "정산 배치 구현", status: store.WorkInProgress, estimate: 16, by: "member", startedAgo: 6},
	{member: "minsu", typ: "버그 수정", title: "알림 지연 원인 조사", status: store.WorkPlanned, estimate: 4, by: "me"},
	{member: "seoyeon", typ: "기능 개발", title: "로그인 화면", status: store.WorkDone, estimate: 10, by: "me", startedAgo: 29, finishedAgo: 22, actual: 12},
	{member: "seoyeon", typ: "기능 개발", title: "버튼 컴포넌트 정리", status: store.WorkDone, estimate: 4, by: "member", startedAgo: 15, finishedAgo: 13, actual: 3},
	{member: "seoyeon", typ: "버그 수정", title: "로그인 오류 문구 수정", status: store.WorkDone, estimate: 2, by: "me", startedAgo: 9, finishedAgo: 8, actual: 2.5},
	{member: "seoyeon", typ: "기능 개발", title: "결제 화면 개편", status: store.WorkInProgress, estimate: 14, by: "member", startedAgo: 4},
	{member: "seoyeon", typ: "코드 리뷰", title: "접근성 점검 리뷰", status: store.WorkPlanned, estimate: 3, by: "me"},
}
