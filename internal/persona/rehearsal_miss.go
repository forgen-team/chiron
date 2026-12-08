package persona

// MissStreak [제안값 보정 행동 (2)]: 에이전트 1순위가 연속 3회 빗나가면 보정한다.
const MissStreak = 3

// RehearsalResult is one recorded rehearsal result as the correction
// needs it.
type RehearsalResult struct {
	// TopHit: the actual reaction was the agent's rank-1 branch.
	TopHit bool
	// Axes are the axis keys the rank-1 branch leaned on (its basis).
	Axes []string
}

// MissedAxes is 보정 행동 (2): when the last MissStreak results
// (oldest first) all missed rank 1, it returns the axes those rank-1 branches
// leaned on, in first-seen order; otherwise nil.
//
// [추정] 리허설과 축의 연결은 빗나간 1순위 갈래의 basis 축으로 정한다: 에이전트가
// 그 축의 근거에 기대어 1순위를 골랐는데 틀렸으니, 그 축의 근거가 오래됐거나
// 조건이 다를 수 있다(연습 화면 문구). 상황 문장에서 축을 추정하지는 않는다.
func MissedAxes(results []RehearsalResult) []string {
	if len(results) < MissStreak {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, r := range results[len(results)-MissStreak:] {
		if r.TopHit {
			return nil
		}
		for _, key := range r.Axes {
			if key != "" && !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	return out
}
