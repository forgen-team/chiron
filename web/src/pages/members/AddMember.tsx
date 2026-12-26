import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import {
  activityKeys, BACKFILL_STEPS, backfillStepLabel, backfillStepMark, backfillStepResult, getBackfill, type BackfillStep,
} from "@/src/shared/api/activity";
import { errorMessage } from "@/src/shared/api/client";
import type { SlackPerson } from "@/src/shared/api/slack";
import { createMember, getMember, teamKeys, type Member } from "@/src/shared/api/team";
import { Button, Checkbox, Sheet } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { touchLink } from "@/src/shared/ui/links";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { usePrinciplesAck } from "../settings/Principles";
import { MemberForm, type MemberFormValues } from "./MemberForm";
import { useScreenParams } from "./screen";
import { SlackPersonPicker } from "./SlackPersonPicker";

/** 진행 창이 되긁기 상태를 다시 읽는 간격. */
export const BACKFILL_POLL_MS = 2000;

/**
 * 팀원 추가(시안 v5 modal) — 주소로 나뉜 세 창:
 * `?new=1` 슬랙에서 고르기 → `?new=form` 슬랙 없이 직접 적기(MemberForm) → 만들면 `?adding=<id>` 진행 창(replace) → 끝나면 새 팀원 페이지(replace).
 * 팀원을 만들면 서버가 8주(56일) 되긁기를 스스로 시작한다.
 */
export function AddMemberDialogs() {
  const { params, go } = useScreenParams();
  // 원칙 확인은 추가 한 번에 한 번만(감사 r6 X8): 첫 창에서 체크하면 '슬랙 없이 직접 적기' 폼은 다시 묻지 않고 그 값을 쓴다.
  // 두 창이 주소(?new=1 → ?new=form)로 나뉘어 있어 값을 여기(두 창의 부모)에 둔다. 창을 모두 닫으면 지운다.
  const [ack, setAck] = useState(false);
  const adding = params.get("adding");
  const step = params.get("new");
  const open = Boolean(adding) || step === "form" || step === "1";
  useEffect(() => { if (!open) { setAck(false); } }, [open]);
  if (adding) { return <BackfillProgress memberId={adding} />; }
  if (step === "form") { return <ManualMemberPanel ack={ack} onClose={() => go({ new: null }, true)} />; }
  if (step === "1") { return <PickFromSlack ack={ack} onAck={setAck} onClose={() => go({ new: null }, true)} onManual={() => go({ new: "form" })} />; }
  return null;
}

/** 만든 뒤: 목록·원칙·추천을 새로 읽고, 진행 창으로 replace(뒤로 가도 고르기 창이 다시 열리지 않게). */
function useOpenProgress() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const { href } = useScreenParams();
  return async (m: Member) => {
    queryClient.setQueryData(teamKeys.member(m.id), m);
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: teamKeys.members }),
      queryClient.invalidateQueries({ queryKey: teamKeys.principles }),
      queryClient.invalidateQueries({ queryKey: ["slack", "people"] }),
    ]);
    navigate(href({ new: null, adding: m.id }), { replace: true });
  };
}

/**
 * 원칙을 아직 확인하지 않았으면(읽기 실패 포함) 한 번 묻는다. 읽는 동안은 묻지 않되(이미 확인한 사람에게 확인란이 잠깐 비치지 않게)
 * 추가 단추는 기다리게 한다(loading).
 */
function useAskPrinciples(): { ask: boolean; loading: boolean } {
  const principles = usePrinciplesAck();
  return { ask: principles.isError || (principles.isSuccess && principles.data === null), loading: principles.isPending };
}

/** 1단계: 슬랙 사람 목록(검색 + 추천, 이미 팀원은 '이미 팀원') · 줄마다 [추가] · 맨 아래 '슬랙 없이 직접 적기'. */
function PickFromSlack({ ack, onAck, onClose, onManual }: { ack: boolean; onAck: (v: boolean) => void; onClose: () => void; onManual: () => void }) {
  const t = useT();
  const { ask: askPrinciples, loading } = useAskPrinciples();
  const openProgress = useOpenProgress();
  const create = useMutation({
    mutationFn: (p: SlackPerson) => createMember({
      displayName: p.name,
      slackName: p.id,
      role: p.title || undefined,
      aliases: p.displayName ? [p.displayName] : undefined,
      principlesAck: askPrinciples ? true : undefined,
    }),
    onSuccess: openProgress,
  });
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t("app.action.member_add")} desktop="dialog">
      <div className="flex flex-col gap-4">
        <p className="text-sm text-fg-secondary">{t("members.add.desc")}</p>
        {askPrinciples ? <Checkbox checked={ack} onCheckedChange={(v) => onAck(v === true)} label={t("members.form.ack")} /> : null}
        <SlackPersonPicker offerSwitch add={{
          onAdd: (p) => create.mutate(p),
          disabled: loading || (askPrinciples && !ack),
          busyId: create.isPending ? create.variables.id : null,
        }} />
        <SaveError error={create.error} />
        <button type="button" className={cn(touchLink, "self-start text-sm")} onClick={onManual}>{t("members.add.manual")}</button>
      </div>
    </Sheet>
  );
}

/**
 * 슬랙 없이 직접 적기: 예전 팀원 추가 옆 패널 그대로(별칭·슬랙 ID·Jira 계정까지 한 요청). 만들면 같은 진행 창으로.
 * 첫 창에서 원칙을 이미 체크했으면(ack) 폼은 다시 묻지 않고, 만들 때 그 확인을 함께 보낸다.
 */
function ManualMemberPanel({ ack, onClose }: { ack: boolean; onClose: () => void }) {
  const t = useT();
  const { ask: askPrinciples, loading } = useAskPrinciples();
  const openProgress = useOpenProgress();
  const create = useMutation({
    // 팀원·별칭·슬랙 ID 를 한 요청(서버 한 트랜잭션)으로 보낸다 — 실패하면 팀원도 남지 않아 다시 눌러도 중복이 생기지 않는다.
    mutationFn: (v: MemberFormValues) => createMember({
      displayName: v.displayName.trim(),
      role: v.role.trim() || undefined,
      startedWithAt: v.startedWithAt || undefined,
      meetingCadenceDays: v.meetingCadenceDays,
      jobFamily: v.jobFamily || undefined,
      githubLogin: v.githubLogin.trim() || undefined,
      jiraAccount: v.jiraAccount.trim() || undefined,
      gitlabAccount: v.gitlabAccount.trim() || undefined,
      bitbucketAccount: v.bitbucketAccount.trim() || undefined,
      calendarEmail: v.calendarEmail.trim() || undefined,
      slackName: v.slackName.trim() || undefined,
      aliases: v.alias.trim() ? [v.alias.trim()] : undefined,
      principlesAck: askPrinciples ? true : undefined,
    }),
    onSuccess: openProgress,
  });
  return (
    <MemberForm title={t("app.action.member_add")} askPrinciples={askPrinciples && !ack} waiting={loading} submitLabel={t("app.action.member_add")} busy={create.isPending}
      error={create.isError ? errorMessage(create.error) : null} onSubmit={(v) => create.mutate(v)} onClose={onClose} />
  );
}

const PENDING_STEPS: BackfillStep[] = BACKFILL_STEPS.map((key) => ({ key, state: "pending", count: 0 }));

/**
 * 2단계 진행 창: 제목 = 이름, 힌트 '지난 8주 읽는 중', 네 줄(슬랙 · GitHub · Jira · 성향 초안) ✓ / … / · 와 결과.
 * 2초마다 다시 읽고 끝나면(done) 새 팀원 페이지로 replace. 수집기가 맥에서 몇 분 뒤에 돌 수 있어 '지금 열기' 도 둔다.
 * Esc·✕ 로 닫아도 팀원 페이지로 간다(읽기는 서버에서 이어진다).
 */
function BackfillProgress({ memberId }: { memberId: string }) {
  const t = useT();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const member = useQuery({ queryKey: teamKeys.member(memberId), queryFn: () => getMember(memberId) });
  const backfill = useQuery({
    queryKey: activityKeys.backfill(memberId),
    queryFn: () => getBackfill(memberId),
    refetchInterval: (query) => (query.state.data?.state === "done" ? false : BACKFILL_POLL_MS),
  });
  const done = backfill.data?.state === "done";
  const memberHref = `/members/${encodeURIComponent(memberId)}`;
  useEffect(() => {
    if (!done) { return; }
    void queryClient.invalidateQueries({ queryKey: activityKeys.timeline(memberId) });
    navigate(memberHref, { replace: true });
  }, [done, memberHref, memberId, navigate, queryClient]);
  const openNow = () => navigate(memberHref, { replace: true });
  const steps = backfill.data?.steps.length ? backfill.data.steps : PENDING_STEPS;
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { openNow(); } }} desktop="dialog"
      title={member.data?.displayName ?? t("app.action.member_add")} description={t("members.add.reading")}
      footer={<Button variant="primary" onClick={openNow}>{t("members.add.open_now")}</Button>}>
      <div className="flex flex-col gap-3">
        <ul aria-label={t("members.add.steps")} aria-busy={!done} className="flex flex-col">
          {steps.map((s) => <StepRow key={s.key} step={s} />)}
        </ul>
        {backfill.isError ? (
          <LoadError compact what={t("members.add.status_what")} error={backfill.error} onRetry={() => void backfill.refetch()} retrying={backfill.isFetching} />
        ) : null}
        <p className="text-sm text-fg-muted">{t("members.add.open_hint")}</p>
      </div>
    </Sheet>
  );
}

function StepRow({ step }: { step: BackfillStep }) {
  const result = backfillStepResult(step);
  return (
    <li className="grid grid-cols-[18px_minmax(0,1fr)_auto] items-center gap-3 border-t border-line py-2 text-sm first:border-t-0">
      <span aria-hidden="true" className={cn("text-center font-semibold", step.state === "done" ? "text-fg" : step.state === "failed" ? "text-warning" : "text-fg-muted")}>
        {backfillStepMark(step.state)}
      </span>
      <span className="text-fg">{backfillStepLabel(step.key)}</span>
      <span className={cn(step.state === "failed" ? "text-warning" : step.state === "done" ? "text-fg-secondary" : "text-fg-muted")}>{result}</span>
    </li>
  );
}
