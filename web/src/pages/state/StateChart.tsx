import { useEffect, useRef, useState, type RefObject } from "react";
import type { Timeline, TimelineEvent, TimelineSeries, TimelineTurn } from "@/src/shared/api/state";
import { shortDate } from "@/src/pages/members/labels";
import { useT } from "@/src/shared/i18n";
import { STATE_AXIS_SHORT } from "./labels";

/** 차트 기본 너비(px). 의존성 없는 SVG — 실제 너비를 재서 viewBox 를 그 폭에 맞춘다(줄이면 글자가 6~7px 로 작아진다). */
const DEFAULT_W = 720;
const MIN_W = 280;
/** 날짜 눈금 사이 최소 간격(px) */
const TICK_GAP = 64;
/**
 * 줄 이름(축·사건)은 그림 왼쪽 칸이 아니라 각 줄 위 머리 줄(NAME_H)에 둔다 — 왼쪽 칸에 두면 긴 이름("Motivation")이
 * 단계 눈금(1·3·5)에 붙어 "Motivation3"으로 읽혔다(oss-r5 M2 / r6 Y11). 왼쪽 칸(LEFT)은 눈금 숫자만 쓴다.
 */
const LEFT = 28;
const RIGHT = 12;
/** 머리 줄 높이 — 이름은 아래쪽(자기 그림 쪽)에 붙여, 위 줄의 눈금 "1"보다 자기 줄 눈금 "5"에 가깝게 읽힌다. */
const NAME_H = 26;
const NAME_Y = NAME_H - 10;
const PLOT_H = 84;
const ROW_H = NAME_H + PLOT_H;
const PAD_Y = 10;
const EVENT_ROW_H = NAME_H + 20;

const DAY = 86_400_000;

interface StateChartProps {
  timeline: Timeline;
  axes: string[];
  showActions: boolean;
  showEvents: boolean;
}

/**
 * 상태 타임라인 그래프: 축마다 1~5 칸, 확정 체크만 잇는 실선 + EWMA 점선.
 * 30일 넘는 빈 구간은 서버가 선을 끊어 보낸다(보간 없음). 좋고 나쁨 색은 쓰지 않는다.
 */
export function StateChart({ timeline, axes, showActions, showEvents }: StateChartProps) {
  const t = useT();
  const [box, W] = useBoxWidth();
  const from = Date.parse(timeline.from);
  const span = Math.max(1, Date.parse(timeline.to) - from);
  const x = (iso: string) => LEFT + ((Date.parse(iso) - from) / span) * (W - LEFT - RIGHT);
  const series = timeline.series.filter((s) => axes.includes(s.axis));
  const actions = showActions ? timeline.events.filter((e) => e.kind === "intervention") : [];
  const others = showEvents ? timeline.events.filter((e) => e.kind === "interruption" || e.kind === "work_over_p90") : [];
  const height = series.length * ROW_H + (actions.length ? EVENT_ROW_H : 0) + (others.length ? EVENT_ROW_H : 0) + 24;
  let y = 0;
  return (
    <div ref={box} className="w-full">
      <svg role="img" aria-label={t("state.chart")} width={W} height={height} viewBox={`0 0 ${W} ${height}`} className="block max-w-full text-fg">
        {series.map((s) => {
          const top = y;
          y += ROW_H;
          return <AxisRow key={s.axis} series={s} top={top} x={x} right={W - RIGHT} turns={timeline.turns.filter((t) => t.axis === s.axis)} />;
        })}
        {others.length ? <EventRow label={t("state.chart.events")} events={others} top={(y += EVENT_ROW_H) - EVENT_ROW_H} x={x} mark="▲" /> : null}
        {actions.length ? <EventRow label={t("state.actions")} events={actions} top={(y += EVENT_ROW_H) - EVENT_ROW_H} x={x} mark="◆" /> : null}
        <DateTicks from={from} span={span} x={x} top={y + 14} plotWidth={W - LEFT - RIGHT} />
      </svg>
    </div>
  );
}

/** 차트를 담은 칸의 실제 너비. 재지 못하면(첫 그림·jsdom) 기본 너비. */
function useBoxWidth(): [RefObject<HTMLDivElement>, number] {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(DEFAULT_W);
  useEffect(() => {
    const el = ref.current;
    if (!el) { return; }
    const measure = () => { const w = Math.round(el.getBoundingClientRect().width); if (w > 0) { setWidth(Math.max(MIN_W, w)); } };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}

function AxisRow({ series, top, x, right, turns }: { series: TimelineSeries; top: number; x: (iso: string) => number; right: number; turns: TimelineTurn[] }) {
  const t = useT();
  const plotTop = top + NAME_H;
  const yOf = (level: number) => plotTop + PAD_Y + ((5 - level) / 4) * (PLOT_H - 2 * PAD_Y);
  const name = STATE_AXIS_SHORT[series.axis] ?? series.label;
  return (
    <g aria-label={t("state.chart.axis", { axis: name })}>
      <text data-row-name="" x={4} y={top + NAME_Y} className="fill-current text-xs" dominantBaseline="middle">{name}</text>
      {[1, 3, 5].map((l) => (
        <g key={l}>
          <line x1={LEFT} x2={right} y1={yOf(l)} y2={yOf(l)} className="stroke-current opacity-10" />
          <text data-level-tick="" x={LEFT - 6} y={yOf(l)} textAnchor="end" dominantBaseline="middle" className="fill-current text-xs opacity-60">{l}</text>
        </g>
      ))}
      {series.segments.map((seg) => (
        <g key={seg.points[0]?.checkId}>
          {series.trendLine && seg.ewma.length > 1 ? (
            <polyline fill="none" strokeDasharray="4 3" className="stroke-current opacity-40" strokeWidth={1.5}
              points={seg.ewma.map((e) => `${x(e.at)},${yOf(e.value)}`).join(" ")} />
          ) : null}
          {series.trendLine && seg.points.length > 1 ? (
            <polyline fill="none" className="stroke-current" strokeWidth={2} points={seg.points.map((p) => `${x(p.at)},${yOf(p.level)}`).join(" ")} />
          ) : null}
          {seg.points.map((p) => (
            <circle key={p.checkId} cx={x(p.at)} cy={yOf(p.level)} r={3.5} className="fill-current">
              <title>{`${shortDate(p.at)} ${name} ${p.level}`}</title>
            </circle>
          ))}
        </g>
      ))}
      {series.unknown.map((p) => (
        <text key={p.checkId} x={x(p.at)} y={yOf(3)} textAnchor="middle" dominantBaseline="middle" className="fill-current text-xs opacity-60">
          ?<title>{`${shortDate(p.at)} ${name} ${t("state.unknown")}`}</title>
        </text>
      ))}
      {turns.map((turn) => (
        <text key={turn.at + turn.kind} x={x(turn.at)} y={plotTop + 6} textAnchor="middle" className="fill-current text-xs">◇<title>{turn.text}</title></text>
      ))}
    </g>
  );
}

function EventRow({ label, events, top, x, mark }: { label: string; events: TimelineEvent[]; top: number; x: (iso: string) => number; mark: string }) {
  return (
    <g aria-label={label}>
      <text data-row-name="" x={4} y={top + NAME_Y} dominantBaseline="middle" className="fill-current text-xs">{label}</text>
      {events.map((e) => (
        <text key={e.kind + e.id} x={x(e.from)} y={top + NAME_H + (EVENT_ROW_H - NAME_H) / 2} textAnchor="middle" dominantBaseline="middle" className="fill-current text-xs opacity-80">
          {mark}<title>{`${shortDate(e.from)} ${e.text}`}</title>
        </text>
      ))}
    </g>
  );
}

function DateTicks({ from, span, x, top, plotWidth }: { from: number; span: number; x: (iso: string) => number; top: number; plotWidth: number }) {
  const days = Math.max(1, Math.round(span / DAY));
  const step = [7, 14, 28, 56].find((s) => (s * plotWidth) / days >= TICK_GAP) ?? 56;
  const ticks: string[] = [];
  for (let d = 0; d <= days; d += step) { ticks.push(new Date(from + d * DAY).toISOString()); }
  return (
    <g aria-hidden="true">
      {ticks.map((tick) => {
        // 오른쪽 끝 눈금은 글자가 그림 밖으로 잘리지 않게 끝 맞춤
        const edge = x(tick) > LEFT + plotWidth - 16;
        return <text key={tick} x={edge ? LEFT + plotWidth + RIGHT : x(tick)} y={top} textAnchor={edge ? "end" : "middle"} className="fill-current text-xs opacity-60">{shortDate(tick)}</text>;
      })}
    </g>
  );
}
