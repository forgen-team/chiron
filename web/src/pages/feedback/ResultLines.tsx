import { KIND_LABEL, shareText, tallyMeta, type CXEvidence, type CXMonth, type CXTally } from "@/src/shared/api/cx";
import { getLang, useT } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { EmptyState, List, ListRow } from "@forgen-team/ui";
import { touchLink } from "@/src/shared/ui/links";

/**
 * 결과 숫자 자리: 숫자마다 표본 수를 같이, 표본이 기준보다 적으면 숫자 대신 "판단 보류".
 * 긍정 = 칭찬, 부정 = 불만·버그(문의는 비율 밖). 사람끼리 견주는 줄 세우기·합산은 그리지 않는다.
 */
export function TallyRow({ tally, minSample, title }: { tally: CXTally; minSample: number; title?: string }) {
  const t = useT();
  const held = tally.positiveShare === null;
  return (
    <ListRow title={title ? `${title} · ${shareText(tally)}` : shareText(tally)} metaLines={2}
      meta={`${tallyMeta(tally)}${held ? t("feedback.min_sample", { count: minSample }) : ""}`}
      badge={held ? { label: t("common.cx.share_hold"), tone: "neutral" } : undefined} />
  );
}

/** 달마다 표본·비율(판단 보류 포함). 표본이 0인 달도 그대로 둔다(빈 달이 보여야 추이가 읽힌다). */
export function MonthRows({ months, label }: { months: CXMonth[]; label: string }) {
  const t = useT();
  return (
    <List aria-label={label}>
      {months.map((m) => (
        <ListRow key={m.month} title={`${monthLabel(m.month)} · ${m.n === 0 && m.question === 0 ? t("feedback.no_feedback") : shareText(m)}`}
          meta={tallyMeta(m)} />
      ))}
    </List>
  );
}

/** "2026-11" → "2026년 11월" / "Nov 2026". */
function monthLabel(month: string): string {
  const [y, mo] = month.split("-");
  if (getLang() === "en") {
    return new Intl.DateTimeFormat("en-US", { timeZone: "UTC", month: "short", year: "numeric" }).format(new Date(Date.UTC(Number(y), Number(mo) - 1, 1)));
  }
  return `${y}년 ${Number(mo)}월`;
}

/** 숫자 뒤의 피드백: 종류 · 날짜 · 기능 → 슬랙 원문(새 탭), PR 링크. */
export function EvidenceRows({ evidence, label, showFeature = true }: { evidence: CXEvidence[]; label: string; showFeature?: boolean }) {
  const t = useT();
  if (evidence.length === 0) { return <EmptyState title={t("feedback.evidence_empty")} />; }
  return (
    <List aria-label={label}>
      {evidence.map((e) => (
        <ListRow key={e.id} href={e.permalink} external metaLines={2}
          title={`${KIND_LABEL[e.kind]} · ${kstDate(e.postedAt)}${showFeature ? ` · ${e.featureTitle}` : ""}`}
          meta={e.text ?? t("feedback.text_gone_link")} />
      ))}
    </List>
  );
}

/** PR 링크들(근거). */
export function PRLinks({ links }: { links: string[] }) {
  if (links.length === 0) { return null; }
  return (
    <span className="flex flex-wrap gap-x-3">
      {links.map((url) => (
        <a key={url} className={touchLink} href={url} target="_blank" rel="noopener noreferrer">PR #{url.split("/").pop()}</a>
      ))}
    </span>
  );
}
