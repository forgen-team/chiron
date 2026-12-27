import { Fragment, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Navigate, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { usePageActionHandlers } from "@/src/app/pageActionsContext";
import { StateTab } from "@/src/pages/state/StateTab";
import { errorMessage } from "@/src/shared/api/client";
import { getToday, todayKeys } from "@/src/shared/api/signals";
import { getAxes, getMember, teamKeys, updateMember, type Member } from "@/src/shared/api/team";
import { Badge, Button, EmptyState, ListSkeleton, Skeleton, useToast } from "@forgen-team/ui";
import { enteredFrom } from "@/src/app/sections";
import { useT } from "@/src/shared/i18n";
import { inlineLink } from "@/src/shared/ui/links";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { DriftSection } from "./DriftSection";
import { KnowTab } from "./KnowTab";
import { shortDate } from "./labels";
import { PortraitLine, focusAxisCard, usePortraitSummaries } from "./Portrait";
import { MemberForm, type MemberFormValues } from "./MemberForm";
import { candidateCount, nextMeetingLabel, signalCount } from "./memberCounts";
import { MemberTabs, PathBar, memberViewOf, tabOfView, tabRedirect, type MemberView } from "./MemberFrame";
import { MemberGrowth } from "./Growth";
import { MemberPromises } from "./Promises";
import { useScreenParams } from "./screen";
import { TalkTab } from "./TalkTab";
import { ActivityTab } from "./ActivityTab";
import { useDeleteMember } from "./useDeleteMember";


/**
 * 팀원 페이지 — 한 사람의 집(v5: 구역에서 여는 2단 페이지): 위 줄(← 구역 · 경로) + 요약 줄 + 탭(사람·1:1·활동·약속·성장 기록).
 * 사람 = 요즘 변화(신호) · 성향(알기) · 요즘 상태. 1:1 = 지금 1:1 화면(MeetingPage, 같은 틀), 그 아래 1:1 기록(?tab=talk: 다음 면담·연습·지난 면담).
 * 활동 = 30일 활동(ActivityTab), 옛 일(배분·만든 기능 피드백)은 그 아래 접힌 '더 보기'. 옛 ?tab=know·state 는 사람, work 는 활동.
 */
export function MemberDetailPage() {
  const t = useT();
  const { id = "" } = useParams();
  const [params] = useSearchParams();
  const member = useQuery({ queryKey: teamKeys.member(id), queryFn: () => getMember(id) });
  const redirect = tabRedirect(id, params.get("tab"));
  if (redirect) { return <Navigate to={redirect} replace />; }
  if (member.isPending) {
    return (
      <Page title={t("app.nav.members")} kind={SECTION_KIND}>
        <div aria-busy="true" aria-label={t("members.info")} className="flex flex-col gap-4"><Skeleton lines={2} /><ListSkeleton rows={6} /></div>
      </Page>
    );
  }
  if (member.isError) {
    return (
      <Page title={t("app.nav.members")} kind={SECTION_KIND}>
        <LoadError error={member.error} notFound={t("members.not_found")} onRetry={() => void member.refetch()} retrying={member.isFetching} />
      </Page>
    );
  }
  return <MemberScreen member={member.data} />;
}

function MemberScreen({ member }: { member: Member }) {
  const t = useT();
  const { params, go } = useScreenParams();
  const m = useMemberActions(member);
  const archived = Boolean(member.archivedAt);
  usePageActionHandlers(archived
    ? { record: null, meeting: null, "member-archive": null, "member-delete": m.askDelete }
    : { "member-archive": m.archive, "member-delete": m.askDelete });
  const view = memberViewOf(params.get("tab"));
  const tab = tabOfView(view);
  const step = view === "history" ? t("members.oo_history") : null;
  return (
    <Page title={member.displayName} top={<PathBar name={member.displayName} tab={tab} step={step} />} kind={SECTION_KIND} ai={view === "person" && !archived}
      badge={archived ? <Badge tone="neutral">{t("members.badge_archived")}</Badge> : undefined}>
      <SaveError error={m.error} />
      {archived ? (
        <EmptyState title={t("members.archived_body", { name: member.displayName, date: shortDate(member.archivedAt!) })}
          action={<Button variant="secondary" loading={m.restoring} onClick={m.restore}>{t("members.restore")}</Button>} />
      ) : (
        <>
          <div className="flex flex-col gap-3">
            <SummaryLine member={member} />
            <MemberPortraitLine memberId={member.id} interactive={view === "person"} />
            <MemberTabs memberId={member.id} active={tab} />
          </div>
          <TabBody member={member} view={view} />
        </>
      )}
      {params.get("edit") === "1" || params.get("edit") === "slack"
        ? <EditPanel member={member} slackFirst={params.get("edit") === "slack"} onClose={() => go({ edit: null }, true)} /> : null}
    </Page>
  );
}

/**
 * 사람 = 요즘 변화(신호·슬랙 지표, 둘 다 없으면 숨김) · 알기(대하는 법·성향 6축·내 판단) · 요즘 상태.
 * 본문 폭 1100px 이상이면 2단(왼쪽 넓게 알기, 오른쪽 요즘 변화 → 요즘 상태), 그 아래는 한 단(요즘 변화 → 알기 → 요즘 상태).
 * 창 폭이 아니라 본문 폭으로 정한다(globals.css person-layout, 컨테이너 쿼리) — Witems 셸 안은 같은 창에서도 본문이 좁다.
 */
function TabBody({ member, view }: { member: Member; view: MemberView }) {
  const axes = useQuery({ queryKey: teamKeys.axes(member.id), queryFn: () => getAxes(member.id), enabled: view === "person" });
  if (view === "history") { return <TalkTab memberId={member.id} />; }
  if (view === "activity") { return <ActivityTab member={member} />; }
  if (view === "promises") { return <MemberPromises memberId={member.id} memberName={member.displayName} />; }
  if (view === "growth") { return <MemberGrowth memberId={member.id} memberName={member.displayName} />; }
  return (
    <div className="person-layout-box">
      <div className="person-layout">
        <DriftSection memberId={member.id} className="person-drift min-w-0" />
        <div className="person-know flex min-w-0 flex-col gap-12">
          <KnowTab memberId={member.id} axes={axes} />
        </div>
        <div className="person-state flex min-w-0 flex-col gap-12">
          <StateTab memberId={member.id} />
        </div>
      </div>
    </div>
  );
}

/** 요약 줄(T-detail "요약 한 줄"): 역할 · 다음 면담 · 근거 후보 n · 신호 n — 0 인 항목은 뺀다. */
function SummaryLine({ member }: { member: Member }) {
  const t = useT();
  const today = useQuery({ queryKey: todayKeys.today(null), queryFn: () => getToday(null) });
  const enc = encodeURIComponent(member.id);
  const candidates = candidateCount(today.data, member.id);
  const signals = signalCount(today.data, member.id);
  const parts: ReactNode[] = [
    member.role,
    member.nextMeetingAt ? <RouterLink key="next" className={inlineLink} href={`/members/${enc}/meetings/next`}>{nextMeetingLabel(member)}</RouterLink> : nextMeetingLabel(member),
    candidates ? <RouterLink key="cand" className={inlineLink} href={`/review?member=${enc}`}>{t("members.candidates", { count: candidates })}</RouterLink> : null,
    signals ? <RouterLink key="sig" className={inlineLink} href={`/members/${enc}`}>{t("members.signals", { count: signals })}</RouterLink> : null,
  ].filter(Boolean);
  return (
    <p aria-label={t("app.title.summary")} className="text-sm text-fg-secondary">
      {parts.map((p, i) => <Fragment key={i}>{i > 0 ? " · " : null}{p}</Fragment>)}
    </p>
  );
}

/** 칩 + 행동 문장 한 줄 — 사람 탭에서는 칩을 누르면 그 성향 카드로 옮긴다. */
function MemberPortraitLine({ memberId, interactive }: { memberId: string; interactive: boolean }) {
  const summary = usePortraitSummaries().get(memberId);
  if (!summary || (summary.labels.length === 0 && !summary.line)) { return null; }
  return <div className="text-sm"><PortraitLine summary={summary} onPick={interactive ? focusAxisCard : undefined} wrap /></div>;
}

/** 페이지 동작: 함께 일하지 않게 됨(바로 + 되돌리기 토스트)·팀원 삭제(일반 확인 + 되돌리기 토스트, useDeleteMember). */
function useMemberActions(member: Member) {
  const t = useT();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const toast = useToast();
  const del = useDeleteMember();
  const refresh = async (m: Member) => {
    queryClient.setQueryData(teamKeys.member(m.id), m);
    await queryClient.invalidateQueries({ queryKey: teamKeys.members });
    await queryClient.invalidateQueries({ queryKey: todayKeys.all });
  };
  const setArchived = useMutation({ mutationFn: (archived: boolean) => updateMember(member.id, { archived }), onSuccess: refresh });
  const archive = () => setArchived.mutate(true, {
    onSuccess: () => {
      navigate(enteredFrom().href, { replace: true });
      toast.undo(t("members.archived_toast", { name: member.displayName }), () => setArchived.mutate(false));
    },
  });
  const askDelete = () => { void del(member, () => navigate(enteredFrom().href, { replace: true })); };
  return {
    archive, askDelete,
    restore: () => setArchived.mutate(false),
    restoring: setArchived.isPending,
    error: setArchived.error,
  };
}

/** 정보 고치기 옆 패널(`?edit=1`, `?edit=slack` = 슬랙 연결 칸을 펼친 채로). */
function EditPanel({ member, slackFirst, onClose }: { member: Member; slackFirst: boolean; onClose: () => void }) {
  const t = useT();
  const queryClient = useQueryClient();
  const update = useMutation({
    mutationFn: (v: MemberFormValues) => updateMember(member.id, {
      displayName: v.displayName.trim(), role: v.role, startedWithAt: v.startedWithAt, meetingCadenceDays: v.meetingCadenceDays, jobFamily: v.jobFamily,
      slackName: v.slackName.trim(), githubLogin: v.githubLogin.trim(), jiraAccount: v.jiraAccount.trim(), calendarEmail: v.calendarEmail.trim(),
      gitlabAccount: v.gitlabAccount.trim(), bitbucketAccount: v.bitbucketAccount.trim(),
    }),
    onSuccess: async (m) => {
      queryClient.setQueryData(teamKeys.member(m.id), m);
      await queryClient.invalidateQueries({ queryKey: teamKeys.members });
      onClose();
    },
  });
  return (
    <MemberForm title={t("app.action.member_edit")} initial={member} askPrinciples={false} slackFirst={slackFirst} submitLabel={t("members.save")} busy={update.isPending}
      error={update.isError ? errorMessage(update.error) : null} onSubmit={(v) => update.mutate(v)} onClose={onClose} />
  );
}
