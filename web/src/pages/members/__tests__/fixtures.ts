import type { Drift } from "@/src/shared/api/drift";
import type { Portrait } from "@/src/shared/api/portrait";
import type { AxisCard, Confidence, Member } from "@/src/shared/api/team";

export const MEMBER: Member = {
  id: "01M", displayName: "지은", role: "백엔드", startedWithAt: "2025-03-02T00:00:00.000Z", meetingCadenceDays: 14,
  focusHoursPerDay: 5, principlesAckAt: "2026-11-01T00:00:00.000Z", archivedAt: null, nextMeetingAt: null, slackName: null, jobFamily: "dev", githubLogin: null, calendarEmail: null, jiraAccount: null,
  createdAt: "2026-11-01T00:00:00.000Z", updatedAt: "2026-11-01T00:00:00.000Z",
};

const LABELS: Record<string, string> = {
  intake: "일 받는 방식", blocked: "막혔을 때 행동", feedback: "피드백 수용",
  motivation_drivers: "동기 요인", stress_signs: "스트레스 드러남", channel: "소통 채널",
};

export function card(key: string, confidence: Confidence, extra: Partial<AxisCard> = {}): AxisCard {
  const withHypothesis = confidence !== "unknown";
  return {
    key, label: LABELS[key], description: `${LABELS[key]} 정의`, sensitive: key === "stress_signs" || key === "motivation_drivers",
    confidence, saidDidConflict: confidence === "conflict",
    evidenceCount: withHypothesis ? 3 : 0, saidCount: withHypothesis ? 1 : 0, didCount: withHypothesis ? 2 : 0,
    newestAt: withHypothesis ? "2026-11-12T00:00:00.000Z" : null,
    strengthCount: withHypothesis ? 1 : 0, cautionCount: 0, explainedCount: 0, coverage: withHypothesis ? "hypothesis" : "none",
    hypotheses: withHypothesis ? [{
      id: `h-${key}`, axisKey: key, statement: `${LABELS[key]} 가설`, situation: null, status: "active", origin: "evidence", polarity: "strength", judging: false, confidence,
      saidDidConflict: confidence === "conflict", supportCount: 2, contraCount: confidence === "conflict" ? 1 : 0, saidCount: 1, didCount: 2,
      newestAt: "2026-11-12T00:00:00.000Z",
    }] : [],
    evidence: withHypothesis ? [{
      id: `e-${key}`, axisKey: key, sourceKind: "observation", observedAt: "2026-11-12T00:00:00.000Z", mode: "did", grade: "G1",
      quote: "질문 7개를 정리해 왔다", situation: null, behavior: null, polarity: "strength", explanationCheck: null, judging: false, excludedAt: null, excludeReason: null, autoAt: null,
      createdAt: "2026-11-12T00:00:00.000Z", links: [{ hypothesisId: `h-${key}`, stance: "support" }],
    }] : [],
    retired: [],
    ...extra,
  };
}

/** 다섯 값이 모두 나오는 카드 6개. */
export function fiveValueAxes(): AxisCard[] {
  return [
    card("intake", "medium"), card("blocked", "conflict"), card("feedback", "low"),
    card("motivation_drivers", "unknown"), card("stress_signs", "unknown"), card("channel", "high"),
  ];
}

/** 아직 만들지 않은 성향 표현(근거 n개로 만들 수 있음). */
export function emptyPortrait(memberId = "01M", usableEvidence = 3): Portrait {
  return {
    memberId, line: { text: "", origin: "", editedAt: null }, labels: [], traits: [], works: [], avoid: [],
    feedback: { where: "", how: "", medium: "", note: "", origin: "", editedAt: null, evidence: [], basis: {} },
    push: { title: "", body: "", origin: "", editedAt: null, evidence: [] },
    draftedAt: null, draftSource: "", usableEvidence, autoEvidence: 0, redrafting: false,
  };
}

/** 슬랙 글이 아직 없는 요즘 변화(말할 것 없음). */
export function emptyDrift(): Drift {
  return { state: "none", changes: [] };
}

/** 팀원 화면이 함께 읽는 성향 표현·질문 은행·1:1 준비·요즘 변화(비어 있음). */
export function portraitRoutes(memberId = "01M") {
  return {
    "GET /portraits": () => ({ portraits: [] }),
    [`GET /members/${memberId}/portrait`]: () => emptyPortrait(memberId),
    "GET /scenarios": () => ({ scenarios: [] }),
    [`GET /members/${memberId}/prep`]: () => ({ prep: null, context: {} }),
    [`GET /members/${memberId}/drift`]: () => emptyDrift(),
  };
}
