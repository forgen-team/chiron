package pseudo

import "strings"

// 이름이 아닌 경우를 따로 본다(2026-12-08 오너 제보: 슬랙 근거의 "전송이"를 성 '전' + 이름 '송이'로
// 읽고 같은 사람으로 묶었다. "배송이"도 같은 경우).
//
// 사전 표기(이름만 등록된 "송이")가 앞 글자에 붙어 나오면 예전에는 앞 글자가 성씨이기만 하면
// 성+이름으로 보고 같은 가명으로 바꿨다(surname_joined). 그런데 한국어에서는 "전송"+"이"처럼
// 낱말 + 조사로도 똑같이 읽힌다. 그래서 붙은 덩어리를 세 단계로 다시 본다.
//
//  1. 나눔(일반 규칙): 덩어리 "앞 글자 + 표기"를 "낱말 W + 조사 P"로 나눌 수 있는가. P 는 표기의
//     끝 글자이고 격조사여야 하며, 조사 짝(이형태)이 맞아야 한다 — 이/은/을/과 는 받침 뒤에만,
//     가/는/를/와 는 받침 없는 글자 뒤에만 온다. 그래서 "박지은"은 "박지"+"은"으로 나뉘지 않는다
//     ('지'에 받침이 없다). 받침 없는 글자로 끝나는 흔한 이름(지은·하은·서은…)은 여기서 모두 빠진다.
//  2. 사람 근거: 덩어리 뒤에 호칭(님·씨·선배…)이 오거나, 이름 뒤에만 붙는 조사가 바로 붙으면
//     ("송이가" — 낱말 "전송"이면 "전송이가"가 되지 않는다) 사람으로 보고 예전대로 한다.
//  3. 낱말 근거: W 가 아래 작은 낱말 사전에 있으면 이름이 아니다(바꾸지 않고 찾음도 남기지 않는다).
//     사전에 없어도 같은 글 안에서 W 가 따로 쓰였으면("정산했는데", "정산 끝") 낱말일 가능성이 높지만
//     확신은 없으니, 같은 사람으로 묶지 않고 확인 필요(glued — 보류·가리기)로 보낸다.
//
// 나뉘지 않거나 낱말 근거가 없으면 예전과 같다(성씨면 묶고 확인받기, 아니면 보류).
//
// 놓칠 위험과 대가: 정말로 "전송이"라는 사람이 있고, 그 사람의 전체 이름이 사전에 없으며, 호칭 없이
// 이름만 쓰인 경우에만 원문 그대로 나간다. 팀원은 표시 이름(전체 이름)이 사전에 먼저 등록되므로
// "전송이"라는 팀원은 전체 표기로 먼저 바뀐다(가장 긴 표기 우선). 남는 경우는 사전에 없는 사람의
// 이름이고, 그런 이름은 원래도 호칭이 없으면 잡지 않는다(호칭이 붙으면 이름 후보 검사가 잡는다).
// 그래서 낱말 사전은 "낱말 + 조사"로 읽히는 일이 압도적으로 흔한 업무 낱말만 둔다. 같은 글 근거만
// 있을 때는 원문을 보내지 않고 보류하므로 새는 것은 늘지 않는다 — 대가는 확인 한 번이다.

// caseParticles: 표기 끝에 올 수 있는 격조사와 받침 조건.
// [추정] 이름 끝 글자와 겹칠 수 있는 한 글자 격조사만 둔다(호칭 "님", 부르는 말 "아/야"는 뺀다 —
// "송이야"는 이름을 부르는 말이기도 하다).
const (
	anyFinal = iota
	needFinal
	noFinal
	noFinalOrRieul // 로: 받침 없거나 ㄹ 받침 뒤
)

var caseParticles = map[string]int{
	"이": needFinal, "은": needFinal, "을": needFinal, "과": needFinal,
	"가": noFinal, "는": noFinal, "를": noFinal, "와": noFinal,
	"로": noFinalOrRieul,
	"의": anyFinal, "에": anyFinal, "도": anyFinal, "만": anyFinal,
}

// commonWords: "낱말 + 조사"가 업무 글에서 흔해서 이름으로 볼 이유가 없는 낱말.
// [추정] 앞 글자가 성씨로도 쓰이는 낱말 위주로 골랐다(성씨가 아니면 원래 묶지 않는다). 오너가 든
// 예(전송·배송·발송·수송·운송·이송·방송·반송)와 같은 꼴(-송), 개발·운영 글에 흔한 낱말을 넣었다.
// 실제 이름과 겹치기 쉬운 낱말(이하→이하은, 정지→정지은, 유지→유지은)은 넣지 않는다.
// 빠진 낱말은 같은 글 근거나 "이름이 아니에요"(예외 목록)로 풀린다.
var commonWords = toSet(
	"전송", "배송", "발송", "수송", "운송", "이송", "방송", "반송", "탁송", "우송", "소송",
	"설정", "지정", "조정", "인정", "선정", "추정", "고정", "안정",
	"반영", "변경", "구현", "표현", "구성", "기준", "표준", "설명", "이동", "전환", "연결", "고민", "지연",
)

// personFollowers: 덩어리 바로 뒤(한 칸 띄어도)에 오면 사람으로 보는 호칭. "군"·"양"은 붙어 있을
// 때만 본다("전송이 양이 많다"의 '양'은 호칭이 아니다).
var (
	personFollowers = append([]string{"님", "씨"}, koTitles...)
	attachedOnly    = []string{"군", "양"}
)

// nameOnlyParticles: 이름 뒤 '이'(지은이·송이) 다음에만 붙는 조사. 낱말+'이' 뒤에는 오지 않는다.
var nameOnlyParticles = []string{"가", "는", "를", "한테", "에게", "께"}

// verbalizers: 낱말 바로 뒤에 붙어 그 낱말이 따로 쓰였음을 보여 주는 글자("정산했는데", "전송된").
var verbalizers = toSet("하", "한", "할", "함", "합", "했", "해", "되", "된", "될", "됨", "됐", "돼", "시")

type verdict int

const (
	verdictName   verdict = iota // 예전대로(성씨면 묶고, 아니면 보류)
	verdictWord                  // 낱말 + 조사: 이름이 아니다
	verdictUnsure                // 낱말일 수 있다: 묶지 않고 확인 필요(보류)
)

// wordVerdict judges src[surf-1:end] — a dictionary surface src[surf:end] glued to the
// rune before it — as described above. ctx is the whole text, for the "used alone" check.
func wordVerdict(src []rune, surf, end int, ctx []rune) verdict {
	if surf < 1 || !isHangulSyllable(src[surf-1]) {
		return verdictName
	}
	for _, r := range src[surf:end] {
		if !isHangulSyllable(r) {
			return verdictName
		}
	}
	w, p, ok := splitParticle(src[surf-1], src[surf:end])
	if !ok || personAfter(src[end:], p) {
		return verdictName
	}
	if commonWords[w] {
		return verdictWord
	}
	if usedAlone(ctx, []rune(w), []rune(p)[0]) {
		return verdictUnsure
	}
	return verdictName
}

// splitParticle splits prev+surface into word + case particle (the surface's last syllable).
func splitParticle(prev rune, surface []rune) (word, particle string, ok bool) {
	if len(surface) < 2 {
		return "", "", false
	}
	last := surface[len(surface)-2]
	p := string(surface[len(surface)-1])
	cond, found := caseParticles[p]
	if !found || !finalFits(last, cond) {
		return "", "", false
	}
	return string(prev) + string(surface[:len(surface)-1]), p, true
}

func finalFits(r rune, cond int) bool {
	final := (r - 0xAC00) % 28
	switch cond {
	case needFinal:
		return final != 0
	case noFinal:
		return final == 0
	case noFinalOrRieul:
		return final == 0 || final == 8
	}
	return true
}

// personAfter: an honorific follows (one space allowed, as in "송이 씨"), or a
// particle that only follows a name's '이' is glued right after it.
func personAfter(rest []rune, particle string) bool {
	for _, h := range personFollowers {
		if honorificAt(rest, h) || (len(rest) > 0 && rest[0] == ' ' && honorificAt(rest[1:], h)) {
			return true
		}
	}
	for _, h := range attachedOnly {
		if honorificAt(rest, h) {
			return true
		}
	}
	if particle != "이" {
		return false
	}
	s := string(rest)
	for _, q := range nameOnlyParticles {
		if strings.HasPrefix(s, q) {
			return true
		}
	}
	return false
}

// honorificAt: s starts with h as a word of its own — h ends the word or a
// particle follows ("씨가", "매니저님"), so "프로세스" is not the title "프로".
func honorificAt(s []rune, h string) bool {
	if !strings.HasPrefix(string(s), h) {
		return false
	}
	rest := s[len([]rune(h)):]
	if len(rest) == 0 || !isWordRune(rest[0]) {
		return true
	}
	if _, ok := caseParticles[string(rest[0])]; ok {
		return true
	}
	for _, q := range []string{"님", "께", "한테", "에게"} {
		if strings.HasPrefix(string(rest), q) {
			return true
		}
	}
	return false
}

// usedAlone: word appears somewhere in ctx at a word start and is followed by
// the end of a word, a case particle other than the ambiguous one, or a
// verbalizer — so it is evidently a word of its own in this text.
func usedAlone(ctx, word []rune, ambiguous rune) bool {
	for i := 0; i+len(word) <= len(ctx); i++ {
		if string(ctx[i:i+len(word)]) != string(word) || (i > 0 && isWordRune(ctx[i-1])) {
			continue
		}
		next := i + len(word)
		if next == len(ctx) || !isWordRune(ctx[next]) {
			return true
		}
		r := ctx[next]
		if r == ambiguous {
			continue
		}
		if _, ok := caseParticles[string(r)]; ok || verbalizers[string(r)] {
			return true
		}
	}
	return false
}
