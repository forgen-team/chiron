import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Badge, Button, Checkbox, List, ListRow, Section, useToast } from "@forgen-team/ui";
import { errorMessage } from "@/src/shared/api/client";
import { promiseKeys, updatePromise, type PromisePatch, type TeamPromise } from "@/src/shared/api/promises";
import type { CandidateCount } from "@/src/shared/api/signals";
import { weekKeys, type WeekOneOnOne } from "@/src/shared/api/week";
import { t as tNow, useT, type MessageKey } from "@/src/shared/i18n";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { STATE_TONE, useLinkText, useStateText } from "../members/Promises";
import { ooCounts } from "./todayFormat";

const enc = encodeURIComponent;
const member = (id: string) => `/members/${enc(id)}`;

const SOURCE_NAME: [keyof CandidateCount["bySource"], MessageKey][] = [
  ["meeting", "today.from.meeting"], ["slack", "today.from.slack"], ["rehearsal", "today.from.rehearsal"], ["check", "today.from.check"],
];

/** "면담 2 · 슬랙 3" — 0 인 출처는 뺀다(옛 처리할 것 상자에서 옮김). 지금 언어로(그리는 Confirm 이 useT 를 쓴다). */
function bySourceText(c: CandidateCount): string {
  return SOURCE_NAME.filter(([k]) => c.bySource[k] > 0).map(([k, key]) => tNow(key, { count: c.bySource[k] })).join(" · ");
}

/** 약속 바꾸기(완료 확정 · 아직이에요 · 내가 할 것 체크) — 이번 주와 약속 목록을 함께 다시 읽는다. */
function usePatchPromise() {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: PromisePatch; toast: MessageKey }) => updatePromise(id, body),
    onSuccess: async (_p, v) => {
      await Promise.all([queryClient.invalidateQueries({ queryKey: weekKeys.all }), queryClient.invalidateQueries({ queryKey: promiseKeys.all })]);
      toast.show(t(v.toast));
    },
    onError: (e) => toast.show(errorMessage(e), { tone: "danger" }),
  });
}

interface SideProps {
  oneOnOnes: WeekOneOnOne[];
  tracked: TeamPromise[];
  mine: TeamPromise[];
  confirm: CandidateCount[];
}

/** 옆 칸: 오늘 1:1 · 약속 따라가기 · 내가 할 것 · 확인할 것(옛 '처리할 것'의 후보 확인). */
export function WeekSide({ oneOnOnes, tracked, mine, confirm }: SideProps) {
  return (
    <div className="flex min-w-0 flex-col gap-6">
      <TodayOneOnOnes items={oneOnOnes} />
      <Tracked items={tracked} />
      <Mine items={mine} />
      {confirm.length > 0 ? <Confirm items={confirm} /> : null}
    </div>
  );
}

function TodayOneOnOnes({ items }: { items: WeekOneOnOne[] }) {
  const t = useT();
  return (
    <Section title={t("today.oo.title")} description={t("today.oo.hint")}>
      {items.length === 0 ? <p className="text-sm text-fg-secondary">{t("today.oo.empty")}</p> : (
        <List aria-label={t("today.oo.title")}>
          {items.map((o) => (
            <ListRow key={o.meetingId} href={`${member(o.memberId)}/meetings/${enc(o.meetingId)}?step=${o.held ? "run" : "prep"}`}
              title={`${o.time ?? t("today.oo.today")} · ${o.memberName}`}
              meta={o.held ? t("today.oo.held") : ooCounts(t, { topics: o.topics, learn: o.learn, open: o.openPromises })} />
          ))}
        </List>
      )}
    </Section>
  );
}

function Tracked({ items }: { items: TeamPromise[] }) {
  const t = useT();
  const linkText = useLinkText();
  const stateText = useStateText();
  const patch = usePatchPromise();
  return (
    <Section title={t("today.track.title")} description={t("today.track.hint")}
      action={<Button asChild size="sm" variant="ghost"><Link to="/promises">{t("today.track.all")}</Link></Button>}>
      {items.length === 0 ? <p className="text-sm text-fg-secondary">{t("today.track.empty")}</p> : (
        <ul className="flex flex-col gap-3" aria-label={t("today.track.title")}>
          {items.map((p) => (
            <li key={p.id} className="flex flex-col gap-1 text-sm">
              {/* 이름·상태 배지 줄과 약속 제목 줄을 나눈다 — 좁은 열(1024)에서 배지가 제목을 "G…"로 밀지 않게(oss-r6 Y2). 제목은 줄바꿈. */}
              <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                {p.link ? <SourceMark kind={p.link.source} /> : null}
                <Link to={`${member(p.memberId)}?tab=promises`} className="font-semibold text-fg hover:underline">{p.memberName}</Link>
                <span className="ml-auto"><Badge tone={STATE_TONE[p.state]}>{stateText(p)}</Badge></span>
              </div>
              <span data-promise-text="" className="break-words text-fg">{p.text}</span>
              <span className="break-words text-fg-secondary" title={linkText(p, true)}>{linkText(p)}</span>
              {p.state === "candidate" ? (
                <span className="flex gap-2">
                  <Button size="sm" variant="secondary" disabled={patch.isPending}
                    onClick={() => patch.mutate({ id: p.id, body: { status: "done" }, toast: "members.promise.toast_done" })}>{t("today.track.confirm")}</Button>
                  <Button size="sm" variant="ghost" disabled={patch.isPending}
                    onClick={() => patch.mutate({ id: p.id, body: { status: p.link?.state ? "doing" : "todo" }, toast: "members.promise.toast_kept" })}>{t("today.track.not_yet")}</Button>
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

function Mine({ items }: { items: TeamPromise[] }) {
  const t = useT();
  const stateText = useStateText();
  const patch = usePatchPromise();
  return (
    <Section title={t("today.mine.title")}>
      {items.length === 0 ? <p className="text-sm text-fg-secondary">{t("today.mine.empty")}</p> : (
        <ul className="flex flex-col gap-2" aria-label={t("today.mine.title")}>
          {items.map((p) => (
            <li key={p.id} className="flex items-center gap-2 text-sm">
              <span className="min-w-0 flex-1">
                <Checkbox label={`${p.memberName} · ${p.text}`} checked={false} disabled={patch.isPending}
                  onCheckedChange={(v: boolean) => { if (v) { patch.mutate({ id: p.id, body: { status: "done" }, toast: "members.promise.toast_marked_done" }); } }} />
              </span>
              <span className={p.state === "late" ? "flex-none text-fg-warning" : "flex-none text-fg-secondary"}>{stateText(p)}</span>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

function Confirm({ items }: { items: CandidateCount[] }) {
  const t = useT();
  return (
    <Section title={t("today.confirm.title")} description={t("today.confirm.hint")}
      action={<Button asChild size="sm" variant="ghost"><Link to="/review">{t("today.see_all")}</Link></Button>}>
      <List aria-label={t("today.confirm.title")}>
        {items.map((c) => (
          <ListRow key={c.memberId} href={`/review?member=${enc(c.memberId)}`} title={t("today.candidate_row", { name: c.memberName, count: c.total })} meta={bySourceText(c)} />
        ))}
      </List>
    </Section>
  );
}
