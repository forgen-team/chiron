import { Link } from "react-router-dom";
import { Section } from "@forgen-team/ui";
import type { FlowCell, WeekTeamRow } from "@/src/shared/api/week";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { PortraitLine, usePortraitSummaries } from "../members/Portrait";

const STEPS: MessageKey[] = ["today.team.flow.prep", "today.team.flow.run", "today.team.flow.follow", "today.team.flow.evidence"];

const CELL_CLASS: Record<FlowCell, string> = {
  done: "bg-canvas-muted text-fg-secondary",
  late: "bg-warning-subtle text-fg-warning",
  now: "bg-accent-subtle text-fg",
  "": "border border-line text-fg-muted",
};

/**
 * 팀 한눈에: 이름순 한 줄씩(이름·어떤 사람 / 마지막 1:1 / 흐름 준비·진행·후속·근거 / 열린 약속 / 신호).
 * 줄을 누르면 이번 주를 그 사람 기준으로(?focus=), 이름은 팀원 화면. 점수·순위 칸은 없다.
 */
export function WeekTeam({ rows, focus, onFocus }: { rows: WeekTeamRow[]; focus: string | null; onFocus: (id: string | null) => void }) {
  const t = useT();
  const portraits = usePortraitSummaries();
  if (rows.length === 0) { return null; }
  return (
    <Section title={t("today.team.title")} description={t("today.team.hint")}>
      <div className="overflow-x-auto">
        <table className="w-full min-w-[640px] text-sm" aria-label={t("today.team.title")}>
          <thead>
            <tr className="whitespace-nowrap text-left text-xs text-fg-secondary">
              <th scope="col" className="py-2 pr-3 font-normal">{t("today.team.name")}</th>
              <th scope="col" className="py-2 pr-3 font-normal">{t("today.team.last")}</th>
              <th scope="col" className="py-2 pr-3 font-normal">{t("today.team.flow")}</th>
              <th scope="col" className="py-2 pr-3 text-right font-normal">{t("today.team.promises")}</th>
              <th scope="col" className="py-2 text-right font-normal">{t("today.team.signals")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => {
              const on = focus === r.memberId;
              return (
                <tr key={r.memberId} className={cn("cursor-pointer border-t border-line hover:bg-canvas-hover", on && "bg-canvas-subtle")}
                  onClick={() => onFocus(on ? null : r.memberId)} data-focus={on ? "" : undefined}>
                  <td className="max-w-[320px] py-2 pr-3">
                    <span className="flex items-center gap-2">
                      <Link to={`/members/${encodeURIComponent(r.memberId)}`} className="font-semibold text-fg hover:underline" onClick={(e) => e.stopPropagation()}>{r.memberName}</Link>
                      <button type="button" className="text-xs text-fg-secondary underline-offset-2 hover:underline" aria-pressed={on}
                        aria-label={t("today.team.focus", { name: r.memberName })} onClick={(e) => { e.stopPropagation(); onFocus(on ? null : r.memberId); }}>
                        {on ? "●" : "○"}
                      </button>
                    </span>
                    {/* 좁은 폭(1024)에서도 칩·문장을 자르지 않고 줄을 바꾼다(oss-r6). 넓은 폭은 한 줄에 들어가 모양이 같다. */}
                    <span className="mt-1 block text-xs" data-team-portrait=""><PortraitLine summary={portraits.get(r.memberId)} wrap /></span>
                  </td>
                  <td className={cn("whitespace-nowrap py-2 pr-3", r.late ? "text-fg-warning" : "text-fg-secondary")}>{lastText(r, t)}</td>
                  <td className="py-2 pr-3">
                    <span className="flex gap-1">
                      {r.flow.map((cell, i) => (
                        <span key={STEPS[i]} className={cn("whitespace-nowrap px-1 py-0 text-xs", CELL_CLASS[cell])}
                          title={cell ? `${t(STEPS[i])} · ${t(`today.team.flow.${cell}` as MessageKey)}` : t(STEPS[i])}>
                          {t(STEPS[i])}
                          {cell ? <span className="sr-only">{` · ${t(`today.team.flow.${cell}` as MessageKey)}`}</span> : null}
                        </span>
                      ))}
                    </span>
                  </td>
                  <td className="py-2 pr-3 text-right tabular-nums">{r.openPromises}</td>
                  <td className="py-2 text-right tabular-nums">{r.signals}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </Section>
  );
}

function lastText(r: WeekTeamRow, t: ReturnType<typeof useT>): string {
  if (r.daysSince === null) { return t("today.team.never"); }
  if (r.daysSince === 0) { return t("today.team.today"); }
  return t("today.team.days_ago", { count: r.daysSince });
}
