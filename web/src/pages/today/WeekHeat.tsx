import { Section } from "@forgen-team/ui";
import type { WeekHeatCell, WeekView } from "@/src/shared/api/week";
import { useT } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { slashDay } from "./todayFormat";

const BAR_MAX = 24; // px
const PARTS = [["s", "var(--src-s)"], ["g", "var(--src-g)"], ["j", "var(--src-j)"]] as const;

const total = (c: WeekHeatCell) => c.s + c.g + c.j;
/** 합류 전 칸: 옅은 빗금 */
const BEFORE = { backgroundImage: "repeating-linear-gradient(135deg, var(--fg-color-line, currentColor) 0 1px, transparent 1px 4px)", opacity: 0.5 };

/**
 * 지난 4주 열지도: 팀원 한 줄 × 평일 20칸. 막대 = 슬랙·GitHub·Jira 활동(그 사람의 4주 중 가장 많은 날을 꽉 찬 칸으로 —
 * 사람끼리 비교하지 않는다), 아래 표시 = 1:1 · 약속 기한 · 약속 못 지킴, 합류 전은 빗금.
 */
export function WeekHeat({ heat, today }: { heat: WeekView["heat"]; today: string }) {
  const t = useT();
  if (heat.rows.length === 0 || heat.days.length === 0) { return null; }
  const letters = Array.from(t("today.heat.weekdays"));
  return (
    <Section title={t("today.heat.title")} description={t("today.heat.hint")}>
      <div className="overflow-x-auto">
        <table className="w-full min-w-[720px] border-separate border-spacing-x-0.5 text-xs" aria-label={t("today.heat.title")}>
          <thead>
            <tr className="text-fg-muted">
              <th scope="col" className="w-24" />
              {heat.days.map((d, i) => (
                <th key={d} scope="col" className={cn("font-normal", i % 5 === 0 && "pl-2")} title={slashDay(d)}>
                  <span className="block">{i % 5 === 0 ? slashDay(d) : " "}</span>
                  <span className={cn("block", d === today && "font-semibold text-fg")}>{letters[i % 5] ?? ""}</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {heat.rows.map((r) => {
              const max = Math.max(1, ...r.cells.map((c) => total(c)));
              return (
                <tr key={r.memberId}>
                  <th scope="row" className="truncate pr-2 text-left font-normal text-fg">{r.memberName}</th>
                  {r.cells.map((c, i) => (
                    <td key={heat.days[i]} className={cn("p-0 align-bottom", i % 5 === 0 && "pl-2")}>
                      <HeatCell cell={c} max={max} day={heat.days[i]} future={heat.days[i] > today} />
                    </td>
                  ))}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <Legend />
    </Section>
  );
}

function HeatCell({ cell, max, day, future }: { cell: WeekHeatCell; max: number; day: string; future: boolean }) {
  const t = useT();
  const label = [
    slashDay(day),
    ...PARTS.filter(([k]) => cell[k] > 0).map(([k]) => `${k.toUpperCase()} ${cell[k]}`),
    cell.oneOnOne ? t("today.heat.oo") : "",
    cell.missed ? t("today.heat.missed") : cell.due ? t("today.heat.due") : "",
    cell.before ? t("today.heat.before") : "",
  ].filter(Boolean).join(" · ");
  return (
    <span role="img" aria-label={label} title={label} className="flex flex-col items-stretch gap-1">
      <span className={cn("flex h-6 flex-col-reverse overflow-hidden", !cell.before && !future && "bg-canvas-subtle")} style={cell.before ? BEFORE : undefined}>
        {cell.before || future ? null : PARTS.map(([k, color]) => (
          cell[k] > 0 ? <span key={k} style={{ height: Math.max(2, Math.round((cell[k] / max) * BAR_MAX)), background: color }} /> : null
        ))}
      </span>
      <span className="flex h-2 items-center justify-center gap-1">
        {cell.oneOnOne ? <span className="h-1.5 w-1.5 rounded-full bg-fg" /> : null}
        {cell.missed ? <span className="h-1.5 w-1.5 rotate-45 bg-warning" /> : cell.due ? <span className="h-1.5 w-1.5 rotate-45 border border-fg-secondary" /> : null}
      </span>
    </span>
  );
}

function Legend() {
  const t = useT();
  return (
    <ul className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-fg-secondary">
      <li className="flex items-center gap-1"><SourceMark kind="s" />Slack</li>
      <li className="flex items-center gap-1"><SourceMark kind="g" />GitHub</li>
      <li className="flex items-center gap-1"><SourceMark kind="j" />Jira</li>
      <li className="flex items-center gap-1"><span className="h-1.5 w-1.5 rounded-full bg-fg" />{t("today.heat.oo")}</li>
      <li className="flex items-center gap-1"><span className="h-1.5 w-1.5 rotate-45 border border-fg-secondary" />{t("today.heat.due")}</li>
      <li className="flex items-center gap-1"><span className="h-1.5 w-1.5 rotate-45 bg-warning" />{t("today.heat.missed")}</li>
      <li className="flex items-center gap-1"><span className="h-3 w-3" style={BEFORE} />{t("today.heat.before")}</li>
    </ul>
  );
}
