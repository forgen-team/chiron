import type { MouseEvent, ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { listPortraits, portraitKeys, type PortraitItem, type PortraitSummary } from "@/src/shared/api/portrait";
import type { Confidence } from "@/src/shared/api/team";
import { useT } from "@/src/shared/i18n";
import { CONFIDENCE_LABEL } from "./labels";

/**
 * 성향 표현의 작은 조각들 — 확신 3칸 표시, 라벨 칩, 칩 + 행동 문장 한 줄(팀원 머리·1:1 목록·이번 주·팀 표).
 * 칩의 확신은 그 성향 축의 확신(서버가 읽을 때 계산), 충돌이면 "!".
 */

const FILLED: Record<Confidence, number> = { unknown: 0, low: 1, medium: 2, high: 3, conflict: -1 };

/** 확신: 3칸(채운 칸 = 낮음 1 · 중간 2 · 높음 3) 또는 충돌 "!" + 글자. */
export function ConfidenceMark({ level }: { level: Confidence }) {
  useT(); // 언어가 바뀌면 다시 그린다(CONFIDENCE_LABEL 은 읽을 때의 언어)
  const filled = FILLED[level];
  if (filled < 0) {
    return (
      <span className="inline-flex items-center gap-1 whitespace-nowrap text-xs font-semibold text-warning">
        <span aria-hidden="true" className="inline-grid h-4 w-4 place-items-center bg-warning text-xs text-fg-inverse">!</span>
        {CONFIDENCE_LABEL[level]}
      </span>
    );
  }
  return (
    <span className={`inline-flex items-center gap-1 whitespace-nowrap text-xs font-semibold ${level === "unknown" ? "text-fg-muted" : "text-fg-secondary"}`}>
      <span aria-hidden="true" className="inline-flex gap-px">
        {[1, 2, 3].map((i) => <span key={i} className={`inline-block h-2.5 w-1.5 ${i <= filled ? "bg-fg-secondary" : "bg-line"}`} />)}
      </span>
      {CONFIDENCE_LABEL[level]}
    </span>
  );
}

function ChipMark({ level }: { level: Confidence }) {
  const filled = FILLED[level];
  if (filled < 0) { return <span aria-hidden="true" className="text-xs font-semibold text-warning">!</span>; }
  return (
    <span aria-hidden="true" className="inline-flex gap-px">
      {[1, 2, 3].map((i) => <span key={i} className={`inline-block h-2 w-1 ${i <= filled ? "bg-fg-secondary" : "bg-line"}`} />)}
    </span>
  );
}

function chipClass(level: Confidence): string {
  const base = "inline-flex h-6 flex-none items-center gap-1 whitespace-nowrap border bg-canvas px-2 text-xs";
  if (level === "conflict") { return `${base} border-warning text-fg`; }
  if (level === "low" || level === "unknown") { return `${base} border-dashed border-line text-fg-secondary`; }
  return `${base} border-line text-fg`;
}

/**
 * 라벨 칩들. onPick 이 있으면 단추(누르면 그 성향 카드로), 없으면 글자만(목록 행 안 — 링크 안에 단추를 두지 않는다).
 * title·aria 에 "성향 · 확신 · 근거 n건".
 */
export function LabelChips({ labels, onPick }: { labels: PortraitItem[]; onPick?: (axisKey: string, event: MouseEvent<HTMLElement>) => void }) {
  const t = useT();
  return (
    <>
      {labels.map((l) => {
        const title = t("members.portrait.chip_title", { axis: l.axisLabel, level: CONFIDENCE_LABEL[l.confidence], count: l.evidenceCount });
        const body = <>{l.text}<ChipMark level={l.confidence} /></>;
        return onPick ? (
          <button key={l.id} type="button" className={`${chipClass(l.confidence)} cursor-pointer hover:border-accent`} title={title} aria-label={`${l.text} — ${title}`}
            onClick={(e) => onPick(l.axisKey, e)}>{body}</button>
        ) : <span key={l.id} className={chipClass(l.confidence)} title={title}>{body}</span>;
      })}
    </>
  );
}

/** 칩 + 행동 문장 한 줄. 둘 다 없으면 아무것도 그리지 않는다. */
export function PortraitLine({ summary, onPick, wrap = false }: { summary: PortraitSummary | undefined; onPick?: (axisKey: string, event: MouseEvent<HTMLElement>) => void; wrap?: boolean }) {
  if (!summary || (summary.labels.length === 0 && !summary.line)) { return null; }
  return (
    <span className={`flex min-w-0 items-center gap-2 ${wrap ? "flex-wrap" : "overflow-hidden"}`} data-portrait-line="">
      <LabelChips labels={summary.labels} onPick={onPick} />
      {summary.line ? <span className={`text-fg-secondary ${wrap ? "" : "truncate"}`}>{summary.line}</span> : null}
    </span>
  );
}

/**
 * 목록 행 meta: 기존 글자 + 칩·행동 문장(없으면 글자만). 좁은 칸에서도 칩·문장을 자르지 않고 줄을 바꾼다 —
 * 이번 주 "팀 한눈에"(WeekTeam)와 같은 모양(oss-r7 M1). 그래서 ListRow 의 metaLines 는 "all" 로 둔다(2 줄 자르기 없음).
 * 칩은 글자(span)로만 — 행 전체가 링크라 그 안에 단추를 두지 않는다.
 */
export function portraitMeta(text: ReactNode, summary: PortraitSummary | undefined): ReactNode {
  if (!summary || (summary.labels.length === 0 && !summary.line)) { return text; }
  return <>{text ? <span className="block">{text}</span> : null}<span className="mt-1 block"><PortraitLine summary={summary} wrap /></span></>;
}

/** 모든 팀원의 칩 + 한 줄(GET /v1/portraits) — 팀원 id → 요약. */
export function usePortraitSummaries(): Map<string, PortraitSummary> {
  const q = useQuery({ queryKey: portraitKeys.all, queryFn: listPortraits, staleTime: 60_000 });
  return new Map((q.data ?? []).map((p) => [p.memberId, p]));
}

/**
 * 칩을 누르면 같은 화면의 성향 카드(`ax-<key>`)로 옮겨 잠깐 테두리를 보인다.
 * Witems 셸 안에서는 앱이 shadow root 안에 있어 document 대신 칩의 root 에서 찾는다.
 */
export function focusAxisCard(axisKey: string, event: MouseEvent<HTMLElement>) {
  const root = event.currentTarget.getRootNode() as Document | ShadowRoot;
  const card = root.getElementById?.(`ax-${axisKey}`);
  if (!card) { return; }
  card.scrollIntoView?.({ block: "center", behavior: "smooth" });
  card.setAttribute("data-hl", "");
  window.setTimeout(() => card.removeAttribute("data-hl"), 1600);
}
