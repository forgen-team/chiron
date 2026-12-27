import { useState, type MouseEvent } from "react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { CandidateStack } from "@/src/pages/meetings/CandidateCard";
import { errorMessage } from "@/src/shared/api/client";
import type { Decision } from "@/src/shared/api/meetings";
import {
  decideReviewCandidate, listReviewCandidates, reviewKeys, sourceOfChip,
  type ReviewCandidate, type ReviewList, type ReviewStateCandidate,
} from "@/src/shared/api/review";
import { getSlackStatus, slackKeys } from "@/src/shared/api/slack";
import { todayKeys } from "@/src/shared/api/signals";
import { confirmCandidate, discardCandidate, undoStateCandidate } from "@/src/shared/api/state";
import { getAxes, listMembers, teamKeys } from "@/src/shared/api/team";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { useMediaQuery } from "@/src/shared/lib/useMediaQuery";
import { Button, Chip, EmptyState, FilterPopover, LinkTabs, ListSkeleton, Select, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { JoinsNotices } from "./JoinsNotices";
import { OriginPanel } from "./OriginPanel";
import { ReviewItemView, type ItemHandlers } from "./ReviewItems";
import { isPending, itemsOf, patchEvidence, patchState, type ReviewItem } from "./reviewModel";

/** 팀원 Select 의 "모든 팀원" 값(빈 문자열은 SEED Select 에서 값 없음으로 읽힌다) */
const ALL_MEMBERS = "all";
const SOURCE_CHIPS: [string, MessageKey][] = [
  ["", "review.source.all"], ["meeting", "review.source.meeting"], ["slack", "review.source.slack"], ["practice", "review.source.practice"], ["check", "review.source.check"],
];

/**
 * 근거 후보: 면담·슬랙·연습·판단 점검에서 AI 가 낸 근거 후보·상태 후보를 한 곳에서 승인한다.
 * 주소: ?source=meeting|slack|practice|check(API 는 practice → rehearsal) · ?member= · ?tab=pending|done. 칩·탭 전환은 replace.
 * 1024 이상 목록(3fr) + 원문 패널(2fr), 폰은 한 장씩.
 */
export function ReviewPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const t = useT();
  const chip = params.get("source") ?? "";
  const member = params.get("member");
  const tab = params.get("tab") === "done" ? "done" : "pending";
  const filter = { member, source: sourceOfChip(chip) };
  const pendingKey = reviewKeys.list({ ...filter, state: "pending" });
  const doneKey = reviewKeys.list({ ...filter, state: "done" });
  const pendingQ = useQuery({ queryKey: pendingKey, queryFn: () => listReviewCandidates({ ...filter, state: "pending" }) });
  const doneQ = useQuery({ queryKey: doneKey, queryFn: () => listReviewCandidates({ ...filter, state: "done" }) });

  const setParams = (patch: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    Object.entries(patch).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    const q = next.toString();
    navigate({ search: q ? `?${q}` : "" }, { replace: true });
  };

  const pendingItems = itemsOf(pendingQ.data);
  const doneItems = itemsOf(doneQ.data);
  const all = [...pendingItems, ...doneItems];
  const counts = pendingQ.data && doneQ.data ? { pending: all.filter((i) => isPending(i)).length, done: all.filter((i) => !isPending(i)).length } : null;
  const handlers = useItemHandlers(pendingKey, doneKey, all);
  const filtered = Boolean(member || chip);
  const query = tab === "done" ? doneQ : pendingQ;

  return (
    <Page title={t("app.review")} kind={SECTION_KIND}>
      {/* 순서: 화면 안 탭 → 도구줄 */}
      <ReviewTabs tab={tab} counts={counts} params={params} />
      <ReviewToolbar chip={chip} member={member} onChange={setParams} />
      {/* 성씨 붙임 확인 전에는 승인·자동 반영이 막힌다 — 이유와 확인 버튼을 목록 위에 */}
      {tab === "pending" && pendingQ.data ? <JoinsNotices joins={pendingQ.data.joins ?? []} /> : null}
      {query.isPending ? <div aria-busy="true" aria-label={t("app.review")}><ListSkeleton rows={4} /></div> : null}
      {query.isError ? <LoadError what={t("review.what")} error={query.error} onRetry={() => void query.refetch()} /> : null}
      {query.data && counts && filtered && all.length === 0 ? (
        <EmptyState title={t("review.no_match")} action={<Button variant="secondary" onClick={() => setParams({ member: null, source: null })}>{t("review.clear_filters")}</Button>} />
      ) : query.data && tab === "done" ? (
        doneItems.length === 0 ? <EmptyState title={t("review.done_empty")} /> : <Stack items={doneItems} handlers={handlers} focus={null} />
      ) : query.data && counts && all.length === 0 ? (
        // 후보가 한 번도 없었다 — "다 봤어요"가 아니라 어디서 오는지 말한다
        <EmptyState title={t("review.none_yet")} description={t("review.none_yet_hint")} />
      ) : query.data && counts?.pending === 0 ? (
        <>
          <EmptyState title={t("review.all_done")} action={<Button asChild variant="secondary"><Link to="/">{t("review.go_today")}</Link></Button>} />
          {/* 방금 판단한 장은 되돌릴 수 있게 남긴다 */}
          {pendingItems.length > 0 ? <Stack items={pendingItems} handlers={handlers} focus={null} /> : null}
        </>
      ) : query.data ? (
        <PendingView key={params.toString()} items={pendingItems} handlers={handlers} />
      ) : null}
    </Page>
  );
}

/** 상태 후보 판단: 확정(level null = 모름)·버림·되돌리기. */
type StateAction = { kind: "confirm"; level: number | null } | { kind: "discard" } | { kind: "undo" };

/** 판단 요청들. 판단한 장은 목록에 남겨 상태 글자 + [되돌리기]를 보인다(캐시만 고치고 다시 불러오지 않는다). */
function useItemHandlers(pendingKey: readonly unknown[], doneKey: readonly unknown[], all: ReviewItem[]): Omit<ItemHandlers, "onFocus"> {
  const queryClient = useQueryClient();
  const toast = useToast();
  const memberIds = [...new Set(all.filter((i) => i.kind === "evidence").map((i) => i.c.memberId))];
  const axes = useQueries({ queries: memberIds.map((id) => ({ queryKey: teamKeys.axes(id), queryFn: () => getAxes(id) })) });
  const axisLabel = (memberId: string, key: string) => {
    const i = memberIds.indexOf(memberId);
    return axes[i]?.data?.find((a) => a.key === key)?.label ?? key;
  };
  const axisOptions = (memberId: string) => (axes[memberIds.indexOf(memberId)]?.data ?? []).map((a) => ({ value: a.key, label: a.label }));
  const patch = (fn: (list: ReviewList | undefined) => ReviewList | undefined) => {
    queryClient.setQueryData<ReviewList>(pendingKey, fn);
    queryClient.setQueryData<ReviewList>(doneKey, fn);
  };
  /** 다른 필터의 목록은 다음에 열 때 다시 부른다(지금 목록은 판단한 장을 남겨 두려고 다시 부르지 않음). */
  const after = (extra: readonly unknown[]) => Promise.all([
    queryClient.invalidateQueries({ queryKey: reviewKeys.all, refetchType: "none" }),
    queryClient.invalidateQueries({ queryKey: todayKeys.all }),
    queryClient.invalidateQueries({ queryKey: extra }),
  ]);
  const failed = (error: unknown) => toast.show(errorMessage(error), { tone: "danger" });

  const decide = useMutation({
    mutationFn: (v: { c: ReviewCandidate; d: Decision }) => decideReviewCandidate(v.c, v.d),
    onSuccess: async (updated, { c }) => {
      patch((list) => patchEvidence(list, c.id, updated));
      await after(teamKeys.axes(c.memberId));
    },
    onError: failed,
  });
  const decideState = useMutation({
    mutationFn: async (v: { c: ReviewStateCandidate; action: StateAction }): Promise<ReviewStateCandidate["state"]> => {
      switch (v.action.kind) {
        case "discard": await discardCandidate(v.c.id); return "discarded";
        case "undo": await undoStateCandidate(v.c.id); return "pending";
        case "confirm":
          await confirmCandidate(v.c.id, { level: v.action.level, basisNote: v.c.quote, basisMode: v.c.quoteKind === "self_report" ? "said" : "did" });
          return "confirmed";
      }
    },
    onSuccess: async (state, { c }) => {
      patch((list) => patchState(list, c.id, state));
      await after(["state", c.memberId]);
    },
    onError: failed,
  });
  const busyId = decide.isPending ? decide.variables.c.id : decideState.isPending ? decideState.variables.c.id : null;
  return {
    axisLabel, axisOptions, busyId,
    onDecide: (c, d) => decide.mutate({ c, d }),
    onConfirmState: (c, level) => decideState.mutate({ c, action: { kind: "confirm", level } }),
    onDiscardState: (c) => decideState.mutate({ c, action: { kind: "discard" } }),
    onUndoState: (c) => decideState.mutate({ c, action: { kind: "undo" } }),
  };
}

/** 대기 탭: 넓은 화면 = 목록 + 원문 패널, 폰 = 한 장씩(n/N · 이전·다음 후보). */
function PendingView({ items, handlers }: { items: ReviewItem[]; handlers: Omit<ItemHandlers, "onFocus"> }) {
  const t = useT();
  const wide = useMediaQuery("(min-width: 1024px)");
  const [focus, setFocus] = useState<string | null>(null);
  const [index, setIndex] = useState(0);
  if (wide) {
    const current = items.find((i) => i.id === focus) ?? items.find((i) => isPending(i)) ?? items[0];
    return (
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <Stack items={items} handlers={{ ...handlers, onFocus: setFocus }} focus={current?.id ?? null} />
        {current ? <OriginPanel item={current} /> : null}
      </div>
    );
  }
  const pending = items.filter((i) => isPending(i));
  const i = Math.min(index, Math.max(pending.length - 1, 0));
  const shown = pending[i];
  if (!shown) { return null; }
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm text-fg-secondary" aria-live="polite">{i + 1}/{pending.length}</p>
      <Stack items={[shown]} handlers={{ ...handlers, onFocus: () => undefined }} focus={null} />
      <div className="flex gap-2">
        {i > 0 ? <Button variant="ghost" onClick={() => setIndex(i - 1)}>{t("review.previous")}</Button> : null}
        {i < pending.length - 1 ? <Button variant="ghost" onClick={() => setIndex(i + 1)}>{t("review.next")}</Button> : null}
      </div>
    </div>
  );
}

function Stack({ items, handlers, focus }: { items: ReviewItem[]; handlers: Omit<ItemHandlers, "onFocus"> & Partial<Pick<ItemHandlers, "onFocus">>; focus: string | null }) {
  const onFocus = handlers.onFocus ?? (() => undefined);
  return (
    <CandidateStack>
      {items.map((item) => <ReviewItemView key={item.id} item={item} selected={focus === item.id} {...handlers} onFocus={onFocus} />)}
    </CandidateStack>
  );
}

/**
 * 도구줄: 필터 팝오버(폰은 하단 시트) 하나 + 걸린 조건 칩(× 로 풀기). 출처 5칩 + 팀원 N칩을 줄줄이 늘어놓지 않는다.
 * 슬랙 수집이 꺼져 있으면 슬랙 출처를 숨긴다(이미 슬랙으로 걸려 있으면 둔다).
 */
function ReviewToolbar({ chip, member, onChange }: { chip: string; member: string | null; onChange: (patch: Record<string, string | null>) => void }) {
  const t = useT();
  const slack = useQuery({ queryKey: slackKeys.status, queryFn: getSlackStatus });
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const slackOn = slack.data?.settings.enabled === true;
  const sources = SOURCE_CHIPS.filter(([k]) => k !== "slack" || slackOn || chip === "slack");
  const people = (members.data ?? []).filter((m) => !m.archivedAt || m.id === member);
  const sourceKey = SOURCE_CHIPS.find(([k]) => k === chip)?.[1];
  const sourceLabel = sourceKey ? t(sourceKey) : chip;
  const memberName = people.find((m) => m.id === member)?.displayName ?? t("review.member");
  const count = (chip ? 1 : 0) + (member ? 1 : 0);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <FilterPopover label={t("review.filter")} count={count} onReset={count > 0 ? () => onChange({ source: null, member: null }) : undefined}>
        <div role="group" aria-label={t("review.source")} className="flex flex-wrap gap-2">
          {sources.map(([k, label]) => <Chip key={k || "all"} selected={chip === k} onSelectedChange={() => onChange({ source: k || null })}>{t(label)}</Chip>)}
        </div>
        {people.length > 0 ? (
          <Select label={t("review.member")} value={member ?? ALL_MEMBERS} onValueChange={(v) => onChange({ member: v === ALL_MEMBERS ? null : v })}
            options={[{ value: ALL_MEMBERS, label: t("review.all_members") }, ...people.map((m) => ({ value: m.id, label: m.displayName }))]} />
        ) : null}
      </FilterPopover>
      {chip ? <Chip onRemove={() => onChange({ source: null })} removeLabel={t("review.remove_filter", { label: sourceLabel })}>{sourceLabel}</Chip> : null}
      {member ? <Chip onRemove={() => onChange({ member: null })} removeLabel={t("review.remove_filter", { label: memberName })}>{memberName}</Chip> : null}
    </div>
  );
}

/** 대기 n / 확인한 것 n. LinkTabs 는 링크라 push 가 되므로, 누르면 같은 주소로 replace 한다(탭 전환은 기록을 쌓지 않는다). */
function ReviewTabs({ tab, counts, params }: { tab: "pending" | "done"; counts: { pending: number; done: number } | null; params: URLSearchParams }) {
  const navigate = useNavigate();
  const t = useT();
  const hrefOf = (k: "pending" | "done") => {
    const next = new URLSearchParams(params);
    if (k === "done") { next.set("tab", "done"); } else { next.delete("tab"); }
    const q = next.toString();
    return q ? `/review?${q}` : "/review";
  };
  const items = [
    { value: "pending", label: t("review.tab.pending"), href: hrefOf("pending"), count: counts?.pending },
    { value: "done", label: t("review.tab.done"), href: hrefOf("done"), count: counts?.done },
  ];
  const replace = (event: MouseEvent<HTMLDivElement>) => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) { return; }
    const anchor = (event.target as HTMLElement).closest("a");
    if (!anchor) { return; }
    const index = [...event.currentTarget.querySelectorAll("a")].indexOf(anchor);
    if (index < 0 || !items[index]) { return; }
    event.preventDefault();
    navigate(items[index].href, { replace: true });
  };
  return (
    <div onClickCapture={replace}>
      <LinkTabs label={t("review.tabs")} value={tab} items={items} />
    </div>
  );
}

