package statetrack

import (
	"regexp"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Fixed screen text, in i18n.Lang(). Named here so the
// forbidden-word test covers every sentence the server sends, in both languages.
const (
	// CompareNoticeKey is the 고정 문구.
	CompareNoticeKey = "screen.state.compare_notice"
	// ShortTextKey: "기록이 부족해요 → 다음 면담에 상태 체크 넣기".
	ShortTextKey = "screen.state.short"
	// TimelineNoticeKey: — confirmed checks only, no interpolation, same-period links only.
	TimelineNoticeKey = "screen.state.timeline_notice"
)

// FixedTextKeys are the fixed sentences above.
var FixedTextKeys = []string{CompareNoticeKey, ShortTextKey, TimelineNoticeKey}

// CompareNotice is the 고정 문구 in i18n.Lang().
func CompareNotice() string { return i18n.T(CompareNoticeKey) }

// ForbiddenWords are causal / effect / judgement phrases the state screens
// must never show (효과, 개선, 덕분, 때문에 나아짐 …). The fixed notice
// says "때문에 바뀌었다고 볼 수는 없어요", so the bare "때문에" is not listed.
var ForbiddenWords = []string{
	"효과", "개선", "악화", "덕분", "때문에 나아", "때문에 좋아", "때문에 나빠", "나아졌", "좋아졌", "나빠졌",
	"원인", "결과적으로", "성공", "실패", "평균", "점수", "순위",
}

// ForbiddenWordsEN are the English pairs of ForbiddenWords, matched as whole
// words (any case), so "effectiveFrom" or "because" do not count. Like the
// Korean list, the bare "because of" is not listed — only the effect wording.
// Both lists are always checked, whatever the language.
var ForbiddenWordsEN = []string{
	"effect", "effects", "effective", "effectively", "effectiveness",
	"improve", "improved", "improves", "improving", "improvement", "improvements",
	"worsen", "worsened", "worsening", "worsens", "deteriorate", "deteriorated", "deteriorating", "deterioration",
	"thanks to", "got better", "got worse", "became better", "became worse", "better because", "worse because",
	"caused", "causal", "root cause", "as a result", "consequently",
	"success", "successful", "successfully", "succeeded", "failure", "failed",
	"average", "averages", "score", "scores", "scored", "rank", "ranked", "ranking", "rankings",
}

var forbiddenEN = func() *regexp.Regexp {
	alts := make([]string, len(ForbiddenWordsEN))
	for i, w := range ForbiddenWordsEN {
		alts[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(alts, "|") + `)\b`)
}()

// FindForbidden returns the forbidden phrases found in s (Korean and English).
func FindForbidden(s string) []string {
	var hits []string
	for _, w := range ForbiddenWords {
		if strings.Contains(s, w) {
			hits = append(hits, w)
		}
	}
	for _, m := range forbiddenEN.FindAllString(s, -1) {
		hits = append(hits, strings.ToLower(m))
	}
	return hits
}
