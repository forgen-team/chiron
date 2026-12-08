package extract

// Checks for text the persona agent writes (규칙 3·4, "라벨·감정 추론 출력이 없다").

// AgentTextViolation returns why a model-written description (a branch
// summary, a coach comment) must not be shown, or "" when it may stay: a
// personality label, a diagnosis, an emotion judgment or a totalizing phrase.
func AgentTextViolation(s string) string { return string(aiTextViolation(s)) }

// IsJudgingText reports a sentence the extraction would clear today (label,
// diagnosis, emotion judgment, personality judgment, totalizing phrase). Stored
// sentences written before a rule was added are not deleted; screens mark them
// "단정 문장 — 근거 다시 확인" (2026-11-28 리드 결정).
func IsJudgingText(s string) bool { return aiTextViolation(s) != "" }

// HasLabelOrDiagnosis reports a personality label or a diagnosis in text the
// agent speaks in character (a sample reply, a practice line). Emotion words
// are allowed there: they are the character's own words, not a judgment.
func HasLabelOrDiagnosis(s string) bool { return hasLabel(s) || hasDiagnosis(s) }
