import { shortDay } from "@/src/pages/meetings/meetingSteps";
import type { AxisCard, Confidence, ExplanationCheck, Grade, Hypothesis, JobFamily, Mode, Polarity, SourceKind } from "@/src/shared/api/team";
import { getLang, t, type MessageKey } from "@/src/shared/i18n";
import { dayLabel } from "@/src/shared/lib/format";

/**
 * 값 → 사전 키 표를 "읽을 때마다 지금 언어의 문구"로 바꾼다(모듈을 불러올 때 한 번 정해지지 않게).
 * 다른 폴더(설정·면담·연습·상태)도 이 표를 `LABEL[value]` 로 쓰므로 모양(Record<값, string>)은 그대로 둔다.
 * 그리는 컴포넌트는 useT/useLang 을 써서 언어가 바뀌면 다시 그려야 한다.
 */
function labelsOf<K extends string>(keys: Record<K, MessageKey>): Record<K, string> {
  const out = {} as Record<K, string>;
  for (const k of Object.keys(keys) as K[]) {
    Object.defineProperty(out, k, { get: () => t(keys[k]), enumerable: true });
  }
  return out;
}

/** 직군(011). 배분·속도는 개발만(직군). */
export const JOB_LABEL: Record<JobFamily, string> = labelsOf({
  dev: "members.job.dev", design: "members.job.design", pm: "members.job.pm", cx: "members.job.cx", other: "members.job.other",
});

/** "개발" / "직군 미정". */
export function jobText(job: JobFamily | null): string {
  return job ? JOB_LABEL[job] : t("members.job.none");
}

/** 확신도 다섯 값(글자만, 숫자·색 막대 없음). */
export const CONFIDENCE_LABEL: Record<Confidence, string> = labelsOf({
  unknown: "members.confidence.unknown",
  low: "members.confidence.low",
  medium: "members.confidence.medium",
  high: "members.confidence.high",
  conflict: "members.confidence.conflict",
});

export const GRADE_LABEL: Record<Grade, string> = labelsOf({
  G1: "members.grade.g1",
  G2: "members.grade.g2",
  G3: "members.grade.g3",
  G4: "members.grade.g4",
  G5: "members.grade.g5",
});

export const MODE_LABEL: Record<Mode, string> = labelsOf({ said: "members.mode.said", did: "members.mode.did" });

/** 등급 이름에 이미 들어 있는 근거 구분(G1 행동 관찰 = 행동, G2~G4 "(말)" = 말). G5 전언은 둘 다 될 수 있다. */
const GRADE_MODE: Partial<Record<Grade, Mode>> = { G1: "did", G2: "said", G3: "said", G4: "said" };

/** 근거의 구분·등급 한 덩이: 등급 이름이 구분을 말하면 등급만("행동 관찰"), 아니면 "말 · 전언". */
export function evidenceKind(mode: Mode, grade: Grade): string {
  return GRADE_MODE[grade] === mode ? GRADE_LABEL[grade] : `${MODE_LABEL[mode]} · ${GRADE_LABEL[grade]}`;
}

/** 강점 / 주의할 점(약점·위험도 관찰된 행동 + 근거 등급으로만). */
export const POLARITY_LABEL: Record<Polarity, string> = labelsOf({ strength: "members.polarity.strength", caution: "members.polarity.caution" });

/**
 * 근거·가설 행 meta 에 붙이는 짧은 표시: 강점·주의할 점 둘 다 적는다(주의할 점만 눈에 띄지 않게). 없으면 강점.
 * 해명이 붙어 확인을 기다리는 주의할 점은 "사정 있음 — 확인 필요"(주의할 점 개수에 안 듦).
 */
export function polarityTag(polarity: Polarity | undefined, explanationCheck?: ExplanationCheck | null): string {
  if (polarity === "caution" && explanationCheck === "pending") { return t("members.polarity.explained"); }
  return POLARITY_LABEL[polarity ?? "strength"];
}

/** 성향 행의 균형 표시 "강점 n · 주의할 점 m" — 근거가 있으면 0 도 적는다(정책 4: 강점도 약점도 둘 다). */
type BalanceCard = Pick<AxisCard, "evidenceCount" | "strengthCount" | "cautionCount" | "explainedCount">;

/** 균형 줄의 덩어리들("강점 1", "주의할 점 0", "사정 있음 1") — 화면은 덩어리 안에서 줄을 꺾지 않는다. */
export function balanceParts(card: BalanceCard): string[] | null {
  if (card.evidenceCount === 0) { return null; }
  const parts = t("members.balance", { strength: card.strengthCount, caution: card.cautionCount }).split(" · ");
  return card.explainedCount > 0 ? [...parts, t("members.balance_explained", { count: card.explainedCount })] : parts;
}

/** 직접 기록·고쳐서 승인에서 고르는 두 값(label 은 읽을 때 지금 언어). */
export const POLARITY_OPTIONS: { value: Polarity; label: string }[] = (["strength", "caution"] as const).map((value) => ({
  value,
  get label() { return POLARITY_LABEL[value]; },
}));

export const SOURCE_LABEL: Record<SourceKind, string> = labelsOf({
  meeting: "members.source.meeting",
  observation: "members.source.observation",
  manual: "members.source.manual",
  rehearsal_outcome: "members.source.rehearsal_outcome",
  slack: "members.source.slack",
});

/** 근거 입력창 안내 — 지금 언어. */
export function sensitiveNotice(): string {
  return t("members.sensitive_notice");
}

const PRINCIPLE_ITEMS: MessageKey[] = [
  "members.principles.no_rating", "members.principles.sources", "members.principles.local", "members.principles.may_be_wrong",
];

/** 팀원 등록 원칙 문구(화면에 그대로) — 읽을 때 지금 언어. */
export const PRINCIPLES: { readonly lead: string; readonly items: string[] } = {
  get lead() { return t("members.principles.lead"); },
  get items() { return PRINCIPLE_ITEMS.map((key) => t(key)); },
};

/** 저장된 UTC 날짜 → "11/12". 날짜는 하루 단위로 저장되므로 UTC 기준 월/일이 그 날이다. */
export function shortDate(iso: string): string {
  const d = new Date(iso);
  return `${d.getUTCMonth() + 1}/${d.getUTCDate()}`;
}

/** 면담 날짜(하루 단위 저장값): 한국어 "12/3(수)", 영어 "Wed, Dec 3". */
export function meetingDay(iso: string): string {
  return getLang() === "en" ? dayLabel(iso) : shortDay(iso);
}

/** "오늘" / "n일 전". */
export function daysAgo(iso: string, now = new Date()): string {
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
  const d = new Date(iso);
  const day = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate());
  const n = Math.max(0, Math.round((today - day) / 86_400_000));
  return n === 0 ? t("members.date.today") : t("common.date.days_ago", { count: n });
}

/** 오늘(사용자 시간대) "YYYY-MM-DD" — 날짜 입력 기본값. */
export function todayInput(now = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/** "근거 n건(말 a · 행동 b) · 최근 n일 전" (S 값은 보이지 않는다). */
export function evidenceSummary(card: Pick<AxisCard, "evidenceCount" | "saidCount" | "didCount" | "newestAt">): string {
  if (card.evidenceCount === 0) { return t("members.evidence.none"); }
  const recent = card.newestAt ? ` · ${t("members.evidence.recent", { ago: daysAgo(card.newestAt) })}` : "";
  return `${t("members.evidence.summary", { count: card.evidenceCount, said: card.saidCount, did: card.didCount })}${recent}`;
}

const ORDER: Record<Confidence, number> = { conflict: 4, high: 3, medium: 2, low: 1, unknown: 0 };

/** 카드에 대표로 보일 가설: 충돌이 먼저, 그다음 확신도가 높은 것. */
export function leadHypothesis(hypotheses: Hypothesis[]): Hypothesis | null {
  return [...hypotheses].sort((a, b) => ORDER[b.confidence] - ORDER[a.confidence])[0] ?? null;
}

/** 충돌 이름(support/contradict 의 mode 가 다르면 "말-행동 충돌"). */
export function conflictLabel(saidDidConflict: boolean): string {
  return t(saidDidConflict ? "members.conflict.said_did" : "members.conflict.evidence");
}

/** "내 판단 · 근거 n건" (지지·반대 모두 센 수). 내 판단은 확인할 가설 — 근거로 세지 않아 '모름'에서 시작한다. */
export function judgmentBasis(h: Pick<Hypothesis, "supportCount" | "contraCount">): string {
  return t("members.judgment.basis", { count: h.supportCount + h.contraCount });
}
