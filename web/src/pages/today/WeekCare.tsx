import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Badge, Button, Section, useToast } from "@forgen-team/ui";
import { errorMessage } from "@/src/shared/api/client";
import { addGrowthNote, growthKeys } from "@/src/shared/api/growth";
import { getSlackStatus, slackKeys } from "@/src/shared/api/slack";
import { careLater, careLaterUndo, weekKeys, type CareItem, type CareKind, type WeekTeamRow } from "@/src/shared/api/week";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { storedDay } from "@/src/shared/lib/format";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { useLinkText } from "../members/Promises";
import { careLines, careNext, careWhy, initials } from "./weekText";
import { WhyLine } from "@/src/shared/ui/WhyLine";

const enc = encodeURIComponent;

/** 꼬리표 색 — 관찰의 종류만 가른다(점수·순위 아님). */
const KIND_TONE: Record<CareKind, "warning" | "informative" | "neutral" | "positive"> = {
  block: "warning", drift: "informative", weekend: "informative", promise: "warning", meeting: "neutral", kudo: "positive",
};

/**
 * 이번 주 챙길 사람: 이유별 무리(서버 순서) → 카드(아바타 · 이름 · 역할 · 꼬리표 / 이유 / 근거 줄 / 이렇게 / 동작).
 * 나중에 = 7일 숨김, 토스트에서 되돌린다.
 */
export function WeekCare({ items, today, team }: { items: CareItem[]; today: string; team: WeekTeamRow[] }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: weekKeys.all });
  const undo = useMutation({ mutationFn: careLaterUndo, onSuccess: refresh, onError: (e) => toast.show(errorMessage(e), { tone: "danger" }) });
  const later = useMutation({
    mutationFn: (item: CareItem) => careLater(item.memberId),
    onSuccess: async (_v, item) => {
      await refresh();
      toast.undo(t("today.care.later_done", { name: item.memberName }), () => undo.mutate(item.memberId));
    },
    onError: (e) => toast.show(errorMessage(e), { tone: "danger" }),
  });
  return (
    <Section title={t("today.care.title")} description={t("today.care.hint")}>
      {items.length === 0 ? (
        <div className="flex flex-col items-start gap-3">
          <p className="text-sm text-fg-secondary">{t("today.care.empty")}</p>
          <CareEmptyNext team={team} />
        </div>
      ) : (
        <ul className="flex flex-col gap-3" aria-label={t("today.care.title")}>
          {items.map((item) => <CareCard key={item.memberId} item={item} today={today} onLater={() => later.mutate(item)} />)}
        </ul>
      )}
    </Section>
  );
}

/**
 * 챙길 사람이 없을 때 다음 행동 하나(감사 r6 X7②): 슬랙이 꺼져 있으면 [슬랙 연결](연결 › 슬랙 가져오기),
 * 켜져 있으면 1:1 을 가장 오래 안 한 사람(한 번도 안 했으면 먼저, 같으면 서버 순서)의 [1:1 준비]. 슬랙 상태를 읽는 동안은 아무것도 두지 않는다.
 */
function CareEmptyNext({ team }: { team: WeekTeamRow[] }) {
  const t = useT();
  const slack = useQuery({ queryKey: slackKeys.status, queryFn: getSlackStatus });
  if (slack.isPending || team.length === 0) { return null; }
  if (slack.isSuccess && !slack.data.settings.enabled) {
    return <Button asChild size="sm" variant="secondary"><Link to="/settings/slack">{t("today.care.empty_connect")}</Link></Button>;
  }
  const who = longestWithout(team);
  return <Button asChild size="sm" variant="secondary"><Link to={`/members/${enc(who.memberId)}/meetings/next`}>{t("today.care.empty_prep", { name: who.memberName })}</Link></Button>;
}

/** 1:1 을 가장 오래 안 한 사람 — 한 번도 안 했으면(daysSince null) 먼저, 같으면 앞 줄(서버 이름순). */
function longestWithout(team: WeekTeamRow[]): WeekTeamRow {
  const gap = (r: WeekTeamRow) => r.daysSince ?? Number.POSITIVE_INFINITY;
  return team.reduce((best, r) => (gap(r) > gap(best) ? r : best));
}

function CareCard({ item, today, onLater }: { item: CareItem; today: string; onLater: () => void }) {
  const t = useT();
  const linkText = useLinkText();
  const lines = careLines(item, linkText);
  const next = careNext(item);
  const member = `/members/${enc(item.memberId)}`;
  return (
    <li className="flex gap-3 border border-line bg-canvas p-4" data-care-kind={item.kind}>
      <span aria-hidden="true" className="grid h-9 w-9 flex-none place-items-center rounded-full bg-canvas-subtle text-sm font-semibold text-fg-secondary">
        {initials(item.memberName)}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Link to={member} className="font-semibold text-fg hover:underline">{item.memberName}</Link>
          {item.role ? <span className="text-sm text-fg-secondary">{item.role}</span> : null}
          <Badge tone={KIND_TONE[item.kind]}>{t(`today.care.kind.${item.kind}` as MessageKey)}</Badge>
        </div>
        <p className="text-sm text-fg">{careWhy(item, today)}</p>
        {lines.length > 0 ? (
          <ul className="flex flex-col gap-1 text-sm text-fg-secondary">
            {lines.map((l, i) => (
              <li key={i} className="flex items-start gap-2">
                {l.source ? <SourceMark kind={l.source} /> : <span className="w-[18px] flex-none" aria-hidden="true" />}
                {/* 근거 줄은 자르지 않고 줄바꿈(oss-r6 Y2 — 1024 에서 말줄임). */}
                <span data-basis-line="" className="min-w-0 flex-1 break-words">{l.text}</span>
                {l.when ? <span className="flex-none tabular-nums">{l.when}</span> : null}
              </li>
            ))}
          </ul>
        ) : null}
        <div className="flex flex-col gap-1">
          <p className="text-sm"><span className="mr-2 font-semibold text-fg">{t("today.care.try")}</span><span className="text-fg-secondary">{next}</span></p>
          {item.howToBasis && next === item.howTo ? <WhyLine basis={item.howToBasis} label={next} /> : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <CareAction item={item} today={today} member={member} />
          <Button size="sm" variant="ghost" aria-label={t("today.care.later_aria", { name: item.memberName })} onClick={onLater}>{t("today.care.later")}</Button>
        </div>
      </div>
    </li>
  );
}

/** 오늘 1:1 이면 '오늘 1:1 열기', 인정할 일만이면 '성장 기록에 남기기', 그 밖은 '1:1 준비'(잡힌 날이 있으면 날짜). */
function CareAction({ item, today, member }: { item: CareItem; today: string; member: string }) {
  const t = useT();
  const next = `${member}/meetings/next`;
  if (item.nextMeetingAt === today) {
    return <Button asChild size="sm" variant="secondary"><Link to={next}>{t("today.care.open_today")}</Link></Button>;
  }
  if (item.reasons.every((r) => r.kind === "kudo")) {
    return <KudoKeep item={item} />;
  }
  const label = item.nextMeetingAt ? t("today.care.prep_day", { day: storedDay(item.nextMeetingAt) }) : t("today.care.prep");
  return <Button asChild size="sm" variant="secondary"><Link to={next}>{label}</Link></Button>;
}

/** 인정할 일 → 그 자리에서 성장 기록(해낸 것)에 남긴다. 남기면 버튼은 '남겼어요'로 멈춘다. */
function KudoKeep({ item }: { item: CareItem }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const text = item.reasons.find((r) => r.kind === "kudo" && r.promise)?.promise?.text ?? "";
  const keep = useMutation({
    mutationFn: () => addGrowthNote(item.memberId, { kind: "did", text }),
    onSuccess: (growth) => {
      queryClient.setQueryData(growthKeys.member(item.memberId), growth);
      toast.show(t("today.care.growth_saved"));
    },
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  if (keep.isSuccess) {
    return <Button size="sm" variant="secondary" disabled>{t("today.care.growth_done")}</Button>;
  }
  return <Button size="sm" variant="secondary" loading={keep.isPending} disabled={!text} onClick={() => keep.mutate()}>{t("today.care.growth")}</Button>;
}
