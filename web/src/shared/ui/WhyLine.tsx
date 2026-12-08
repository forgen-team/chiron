import { useId, useState, type ReactNode } from "react";
import type { Basis, BasisPost } from "@/src/shared/api/basis";
import { useT } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { inlineLink } from "./links";

const MAX_DAYS = 3;

/** "2026-12-02" → "12/2". */
function md(day: string): string {
  const [, m, d] = day.slice(0, 10).split("-").map(Number);
  return m && d ? `${m}/${d}` : day;
}

/** 날짜 묶음: 최근 3일까지 "12/2·11/30·11/19", 넘으면 "… 외 n일". */
function daysText(days: string[], more: (n: number) => string): string {
  const shown = days.slice(0, MAX_DAYS).map((d) => md(d)).join("·");
  return days.length > MAX_DAYS ? `${shown} ${more(days.length - MAX_DAYS)}` : shown;
}

/**
 * 판단 밑 한 줄 '왜: <관찰된 행동> N번 (날짜·날짜)' + [▸ 원문 N개] — 누르면 그 판단에 쓴 원문만 펼친다.
 * 근거가 없으면 그리지 않는다.
 */
export function WhyLine({ basis, label, className = "" }: { basis: Basis | null | undefined; label: string; className?: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const id = useId();
  if (!basis || basis.count === 0) { return null; }
  const days = daysText(basis.days, (n) => t("common.why.more_days", { count: n }));
  const line = basis.why
    ? t("common.why.line", { why: basis.why, count: basis.count, days })
    : t("common.why.count", { count: basis.count, days });
  return (
    <div className={`flex min-w-0 flex-col gap-1 ${className}`}>
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen((o) => !o)}
        className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-left text-xs text-fg-secondary hover:text-fg">
        <span className="min-w-0">{line}</span>
        <span className="shrink-0 text-fg-muted">{`${open ? "▾" : "▸"} ${t("common.why.posts", { count: basis.posts.length })}`}</span>
      </button>
      {open ? <Originals id={id} label={t("common.why.originals_of", { label })} posts={basis.posts} /> : null}
    </div>
  );
}

/** 원문: 날짜 · #채널(슬랙 링크가 있으면 그 줄이 새 탭 링크) 그 아래 글 전문. */
function Originals({ id, label, posts }: { id: string; label: string; posts: BasisPost[] }) {
  const t = useT();
  return (
    <ul id={id} aria-label={label} className="flex flex-col gap-2 border-l-2 border-line pl-2">
      {posts.map((p) => {
        const meta = [kstDate(p.at), p.place ? `#${p.place}` : ""].filter(Boolean).join(" · ");
        return (
          <li key={p.evidenceId} className="flex min-w-0 flex-col text-xs">
            {p.permalink ? <a href={p.permalink} target="_blank" rel="noopener noreferrer" className={`self-start ${inlineLink}`}>{meta}</a>
              : <span className="text-fg-muted">{meta}</span>}
            <span className="line-clamp-4 whitespace-pre-wrap break-words text-fg-secondary">{p.text || t("common.why.deleted")}</span>
          </li>
        );
      })}
    </ul>
  );
}

export interface WatchItem {
  key: string;
  /** 어느 자리의 판단인지(예: '잘 맞는 것', '피드백 · 1:1'). 목록이 한 자리 것뿐이면(제목이 이미 말함) 비운다. */
  where?: string;
  text: string;
  basis: Basis;
}

/**
 * 근거가 1~2개뿐인 약한 판단 — 본문에서 빼고 맨 아래 '더 지켜볼 것 (근거 부족 N개) ▸'에 접어 둔다.
 * 한 화면에 둘 이상 놓이면 title(접은 것이 무엇인지 + 개수)·label(영역 이름)로 서로 구분한다(oss-r6 Y7). 없으면 그리지 않는다.
 */
export function WatchList({ items, className = "", title, label }: { items: WatchItem[]; className?: string; title?: string; label?: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const id = useId();
  if (items.length === 0) { return null; }
  return (
    <section aria-label={label ?? t("common.watch.aria")} className={`flex flex-col gap-2 border-t border-line pt-3 ${className}`}>
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen((o) => !o)}
        className="self-start text-sm font-semibold text-fg-secondary hover:text-fg">
        {`${title ?? t("common.watch.title", { count: items.length })} ${open ? "▾" : "▸"}`}
      </button>
      {open ? (
        <ul id={id} className="flex flex-col gap-3">
          {items.map((it) => (
            <WatchRow key={it.key} where={it.where} text={it.text}>
              <WhyLine basis={it.basis} label={it.text} />
            </WatchRow>
          ))}
        </ul>
      ) : null}
    </section>
  );
}

function WatchRow({ where, text, children }: { where?: string; text: string; children: ReactNode }) {
  return (
    <li className="flex min-w-0 flex-col gap-1 border-l-4 border-line pl-3">
      {where ? <span className="text-xs text-fg-muted">{where}</span> : null}
      <p className="text-sm text-fg">{text}</p>
      {children}
    </li>
  );
}
