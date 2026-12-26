import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { NotebookPen } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { errorMessage } from "@/src/shared/api/client";
import { getToday, todayKeys, type TodayView } from "@/src/shared/api/signals";
import { listMembers, teamKeys, updateMember, type Member } from "@/src/shared/api/team";
import { Button, Checkbox, EmptyState, FilterPopover, IconButton, List, ListRow, ListSkeleton, Menu, SegmentedControl, SegmentedControlItem, Table, TextField, useToast, type MenuItemDef, type TableColumn } from "@forgen-team/ui";
import { t as tNow, useT } from "@/src/shared/i18n";
import { DemoHint } from "@/src/shared/ui/DemoHint";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { CONFIDENCE_LABEL, shortDate } from "./labels";
import { AddMemberDialogs } from "./AddMember";
import { PortraitLine, portraitMeta, usePortraitSummaries } from "./Portrait";
import { candidateCount, nextMeetingLabel, signalCount } from "./memberCounts";
import { useScreenParams } from "./screen";
import { useDeleteMember } from "./useDeleteMember";
import { prepareFocusAfterRemoval } from "@/src/shared/lib/focusAfterRemoval";

/**
 * 팀원 목록. 이름순 고정 — 어떤 기준으로도 줄 세우지 않는다.
 * 도구줄: 이름 검색 · 필터(함께 일하지 않게 된 사람 `?show=archived`) · 끝에 보기 토글(목록·성향 표 `?view=`). 두 보기 모두 섹션 기준 폭. 팀원 추가는 `?new=1` 창(AddMember: 슬랙에서 고르기 → 진행 → 새 팀원 페이지).
 */
export function MembersPage() {
  const t = useT();
  const { params, go } = useScreenParams();
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const today = useQuery({ queryKey: todayKeys.today(null), queryFn: () => getToday(null) });
  const [search, setSearch] = useState("");
  const axesView = params.get("view") === "axes";
  const archived = params.get("show") === "archived";
  return (
    <Page title={t("app.nav.members")} kind={SECTION_KIND}>
      {/* 도구줄: [검색] [필터] ……… [보기 토글] — 찾기가 앞, 보기 토글은 끝에 따로(검색창 옆에 붙어 무거워 보이지 않게). 높이를 맞춰 한 줄에 */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="w-full sm:w-64">
          <TextField label={<span className="sr-only">{t("members.search")}</span>} placeholder={t("members.search")} value={search}
            onValueChange={({ value }) => setSearch(value)} inputProps={{ type: "search", "aria-label": t("members.search") }} />
        </div>
        <FilterPopover label={t("members.filter")} count={archived ? 1 : 0} onReset={() => go({ show: null }, true)}>
          <Checkbox label={t("members.archived")} checked={archived} onCheckedChange={(on) => go({ show: on ? "archived" : null }, true)} />
        </FilterPopover>
        <div className="sm:ml-auto">
          <SegmentedControl aria-label={t("members.view")} value={axesView ? "axes" : "list"} onValueChange={(v) => go({ view: v === "axes" ? "axes" : null }, true)}>
            <SegmentedControlItem value="list">{t("members.view_list")}</SegmentedControlItem>
            <SegmentedControlItem value="axes">{t("members.view_axes")}</SegmentedControlItem>
          </SegmentedControl>
        </div>
      </div>
      <Body members={members} today={today.data} search={search.trim()} archived={archived} axesView={axesView} />
      <AddMemberDialogs />
    </Page>
  );
}

interface BodyProps {
  members: UseQueryResult<Member[]>;
  today: TodayView | undefined;
  search: string;
  archived: boolean;
  axesView: boolean;
}

function Body({ members, today, search, archived, axesView }: BodyProps) {
  const t = useT();
  const { href } = useScreenParams();
  if (members.isPending) { return <div aria-busy="true" aria-label={t("app.record.member_list")}><ListSkeleton rows={4} /></div>; }
  if (members.isError) {
    return <LoadError what={t("app.record.member_list")} error={members.error} onRetry={() => void members.refetch()} retrying={members.isFetching} />;
  }
  const shown = members.data.filter((m) => Boolean(m.archivedAt) === archived && m.displayName.includes(search));
  if (shown.length === 0) {
    if (search) { return <EmptyState title={t("members.search_empty")} />; }
    if (archived) { return <EmptyState title={t("members.archived_empty")} />; }
    // 활성은 0명이지만 보관한 사람이 있으면 '처음' 문구가 아니라 그 사실 + 보관함 보기 하나(31 G5).
    const kept = members.data.filter((m) => m.archivedAt).length;
    if (kept > 0) {
      return <EmptyState title={t("members.active_empty")} description={t("members.active_empty_hint", { count: kept })}
        action={<Button asChild variant="primary"><RouterLink href={href({ show: "archived" })}>{t("members.show_archived", { count: kept })}</RouterLink></Button>} />;
    }
    return <EmptyState title={t("app.record.no_members")} description={<DemoHint />} action={<Button asChild variant="primary"><RouterLink href={href({ new: "1" })}>{t("app.action.member_add")}</RouterLink></Button>} />;
  }
  if (axesView && !archived) { return <AxesTable members={shown} today={today} />; }
  return (
    <List aria-label={t(archived ? "members.archived" : "members.active")}>
      {shown.map((m) => <MemberRow key={m.id} member={m} today={today} />)}
    </List>
  );
}

/**
 * 목록 행: 행 끝 아이콘 1(면담) + ⋯ — 함께 일하지 않게 됨(되돌리기 토스트)·위험 맨 아래 팀원 삭제(useDeleteMember).
 * 함께 일하지 않게 된 사람은 ⋯ [되돌리기 · 팀원 삭제].
 */
function MemberRow({ member, today }: { member: Member; today: TodayView | undefined }) {
  const t = useT();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const toast = useToast();
  const del = useDeleteMember();
  // 행 안의 한 점: ⋯ 로 보관·되돌리기·삭제할 때 이 행(li)의 이웃을 잡아 행이 빠진 뒤 포커스를 옮긴다(31 G7).
  const anchor = useRef<HTMLSpanElement | null>(null);
  const leaving = () => prepareFocusAfterRemoval(anchor.current?.closest("li") ?? null);
  // 보관하면 이 행은 목록에서 빠져 컴포넌트가 사라진다. mutate(…, { onSuccess }) 콜백은 사라진 뒤에는 불리지 않으므로
  // (TanStack Query) 되돌리기 토스트는 useMutation 쪽 onSuccess 에서 띄운다 — 행이 먼저 사라져도 뜬다(31 G3).
  const setArchived = useMutation({
    mutationFn: (archived: boolean) => updateMember(member.id, { archived }),
    onSuccess: async (m, archived) => {
      queryClient.setQueryData(teamKeys.member(m.id), m);
      if (archived) {
        toast.undo(tNow("members.archived_toast", { name: member.displayName }), () => setArchived.mutate(false));
      }
      await Promise.all([queryClient.invalidateQueries({ queryKey: teamKeys.members }), queryClient.invalidateQueries({ queryKey: todayKeys.all })]);
    },
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  const archive = () => { leaving()(); setArchived.mutate(true); };
  const menu: MenuItemDef[] = [
    member.archivedAt
      ? { key: "restore", label: t("members.restore"), onSelect: () => { leaving()(); setArchived.mutate(false); } }
      : { key: "archive", label: t("app.action.member_archive"), onSelect: archive },
    { key: "delete", label: t("app.action.member_delete"), danger: true, onSelect: () => { const arm = leaving(); void del(member, arm); } },
  ];
  const enc = encodeURIComponent(member.id);
  const portraits = usePortraitSummaries();
  const candidates = candidateCount(today, member.id);
  const signals = signalCount(today, member.id);
  const meta = [
    member.role,
    member.archivedAt ? t("members.archived_since", { date: shortDate(member.archivedAt) }) : nextMeetingLabel(member),
    candidates ? t("members.candidates", { count: candidates }) : null,
    signals ? t("members.signals", { count: signals }) : null,
  ].filter(Boolean).join(" · ");
  return (
    <ListRow href={`/members/${enc}`} title={member.displayName} meta={member.archivedAt ? meta : portraitMeta(meta, portraits.get(member.id))} metaLines="all"
      trailing={(
        <span ref={anchor} className="flex items-center gap-1">
          {member.archivedAt ? null : (
            <IconButton variant="ghost" aria-label={t("app.cmd.member_meeting", { name: member.displayName })} icon={<NotebookPen className="h-4 w-4" aria-hidden="true" />}
              onClick={() => navigate(`/members/${enc}/meetings/next`)} />
          )}
          <Menu label={t("members.more_of", { name: member.displayName })} items={menu} />
        </span>
      )} />
  );
}

type CoverageRow = TodayView["coverage"][number];

/** 성향 표(`?view=axes`): 팀원 × 성향 6개 확신 글자(옛 오늘 화면 "축 채움 현황"을 옮김). */
function AxesTable({ members, today }: { members: Member[]; today: TodayView | undefined }) {
  const t = useT();
  const navigate = useNavigate();
  const portraits = usePortraitSummaries();
  if (!today) { return <div aria-busy="true" aria-label={t("members.view_axes")}><ListSkeleton rows={4} /></div>; }
  const ids = new Set(members.map((m) => m.id));
  const rows = today.coverage.filter((c) => ids.has(c.memberId));
  const axes = today.coverage[0]?.axes ?? [];
  const columns: TableColumn<CoverageRow>[] = [
    { key: "name", header: t("members.col_member"), cell: (r) => (
      <span className="flex flex-col gap-1">{r.memberName}<PortraitLine summary={portraits.get(r.memberId)} wrap /></span>
    ) },
    ...axes.map((a, i): TableColumn<CoverageRow> => ({
      key: a.key, header: a.label,
      cell: (r) => { const c = r.axes[i]; return c ? CONFIDENCE_LABEL[c.confidence] : "—"; },
    })),
  ];
  return (
    <Table caption={t("members.view_axes")} columns={columns} rows={rows} rowKey={(r) => r.memberId}
      onRowClick={(r) => navigate(`/members/${encodeURIComponent(r.memberId)}`)} empty={<EmptyState title={t("app.record.no_members")} />} />
  );
}
