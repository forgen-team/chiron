import { useState, type MouseEvent, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { usePageActionHandlers, usePageTitleParts } from "@/src/app/pageActionsContext";
import type { ScrollState } from "@/src/app/scrollMemory";
import { enteredFrom } from "@/src/app/sections";
import { FeedbackDraftSheet } from "@/src/pages/members/FeedbackDraftSheet";
import { todayInput } from "@/src/pages/members/labels";
import { PrepPrintView } from "@/src/pages/prep/PrepPrintView";
import type { PrepRow } from "@/src/pages/prep/PrepItems";
import { errorMessage } from "@/src/shared/api/client";
import { appendNote } from "@/src/shared/api/feedbackDrafts";
import { getMeeting, holdOf, meetingKeys, type MeetingView } from "@/src/shared/api/meetings";
import { getPrep, scenarioKeys, type PrepResult } from "@/src/shared/api/scenarios";
import { getAxes, getMember, teamKeys, type AxisCard, type Member } from "@/src/shared/api/team";
import { getRatios, workKeys } from "@/src/shared/api/work";
import { LinkTabs, Skeleton, useConfirm, useToast } from "@forgen-team/ui";
import { Check } from "lucide-react";
import { touchLink } from "@/src/shared/ui/links";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { t as tNow, useT } from "@/src/shared/i18n";
import { MemberTabs, oneOnOneHistoryHref, PathBar } from "@/src/pages/members/MemberFrame";
import { HoldNotice } from "./HoldNotice";
import { STATE_AXIS_LABEL } from "./labels";
import { useMeetingMutations, type EstimateAnswer, type RecordDraft, type SaveInput } from "./meetingActions";
import { useLeaveGuard, usePendingNotes } from "./meetingLeave";
import { STEPS, STEP_LABEL, finishDay, meetingDayOf, pendingCount, stepDone, stepHref, stepOf, type Step } from "./meetingSteps";
import { OneOnOneFollow } from "./OneOnOneFollow";
import { OneOnOnePrep } from "./OneOnOnePrep";
import { OneOnOneRun, ratiosToCheck } from "./OneOnOneRun";
import { ReviewStep } from "./ReviewStep";
import { useTalk, useTalkMutations } from "./talkActions";

/**
 * 면담 화면 종류 하나("한 화면에 폭이 다른 템플릿을 섞지 않는다") — 세 단계 모두 주-보조 2단이라 split(정책 20 §7).
 * 불러오는 중·실패도 같은 폭이라 화면이 뜰 때·단계를 옮길 때 폭이 바뀌지 않는다(화면 점검 C13).
 */
const MEETING_KIND = "split";

/** 저장하고 마치기 뒤 들어온 구역으로 — 그 구역의 스크롤을 되살린다(경로 줄 ← 와 같다). */
const RESTORE: ScrollState = { restoreScroll: true };

/** 셸 ← 가 없는 자리(단독판)에서 Page 가 그리는 뒤로 가기 — 그 팀원. */
function backTo(memberId: string, name: string) {
  return { to: `/members/${encodeURIComponent(memberId)}`, label: tNow("meetings.back", { name }) };
}

/**
 * /members/:id/meetings/:mid?step=prep|run|follow — 한 1:1 = 팀원 페이지의 1:1 탭(v5), 3단계 준비 → 진행 → 후속.
 * 준비(이야깃거리·알아 갈 것·나만 보는 메모) → 진행(함께 보는 메모·물어볼 것·안건 체크, [1:1 마치기]) →
 * 후속(근거 후보·팀원에게 보낼 정리·다음 1:1, [저장하고 마치기]). 옛 ?step=record·review 도 받는다. 단계 이동은 기록을 쌓는다(push).
 */
export function MeetingPage() {
  const t = useT();
  const { id = "", mid = "" } = useParams();
  const member = useQuery({ queryKey: teamKeys.member(id), queryFn: () => getMember(id) });
  const meeting = useQuery({ queryKey: meetingKeys.one(mid), queryFn: () => getMeeting(mid) });
  const name = member.data?.displayName ?? t("meetings.member");
  const title = t("app.title.meeting_of", { name });
  if (meeting.isError || member.isError) {
    const error = meeting.error ?? member.error;
    return (
      <Page title={title} back={backTo(id, name)} kind={MEETING_KIND}>
        <LoadError error={error} notFound={t("meetings.not_found")}
          onRetry={() => { void meeting.refetch(); void member.refetch(); }} />
      </Page>
    );
  }
  if (!meeting.data || !member.data) {
    return (
      <Page title={title} back={backTo(id, name)} kind={MEETING_KIND}>
        <div aria-busy="true" aria-label={t("common.loading")} className="flex flex-col gap-6"><Skeleton lines={2} /><Skeleton lines={5} /></div>
      </Page>
    );
  }
  return <MeetingScreen member={member.data} view={meeting.data} />;
}

function draftOf(view: MeetingView): RecordDraft {
  return { heldAt: view.meeting.heldAt?.slice(0, 10) ?? todayInput(), note: view.meeting.rawNote ?? "", answers: {} };
}

type Phase = "idle" | "masking" | "extracting";

function MeetingScreen({ member, view }: { member: Member; view: MeetingView }) {
  const t = useT();
  const { pathname, search } = useLocation();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const toast = useToast();
  const meetingId = view.meeting.id;
  const m = useMeetingMutations(meetingId, member.id);
  const talk = useTalk(meetingId);
  const talkM = useTalkMutations(meetingId);
  const step = stepOf(params.get("step"), view.meeting);
  const planned = view.meeting.status === "planned";
  const axes = useQuery({ queryKey: teamKeys.axes(member.id), queryFn: () => getAxes(member.id) });
  // 준비(질문 바꾸기·빼기·날짜)는 그 팀원의 준비 중인 면담에만 — 이 면담이 그것일 때만 고칠 수 있다.
  const prepQuery = useQuery({ queryKey: scenarioKeys.prep(member.id), queryFn: () => getPrep(member.id), enabled: planned });
  const prep: PrepResult | null = planned && prepQuery.data?.prep?.meetingId === meetingId ? prepQuery.data : null;
  const ratiosQuery = useQuery({ queryKey: workKeys.ratios(member.id), queryFn: () => getRatios(member.id), enabled: member.jobFamily === "dev" });
  const ratios = member.jobFamily === "dev" ? ratiosToCheck(ratiosQuery.data) : [];

  const [draft, setDraft] = useState<RecordDraft>(() => draftOf(view));
  const [phase, setPhase] = useState<Phase>("idle");
  const [problem, setProblem] = useState<string | null>(null);
  const [focusQuote, setFocusQuote] = useState<string | null>(null);
  const [toFollowBusy, setToFollowBusy] = useState(false);
  const saved = draftOf(view);
  const answers: EstimateAnswer[] = ratios.filter((r) => (draft.answers[r.typeKey] ?? "").trim())
    .map((r) => ({ typeKey: r.typeKey, shownRatio: r.ratio, memberView: draft.answers[r.typeKey].trim() }));
  const changed = draft.note !== saved.note || (!planned && draft.heldAt !== saved.heldAt);
  // 버튼으로만 저장되는 것(함께 보는 메모·면담한 날·추정 확인 답)
  const unsaved = changed || answers.length > 0;
  const notes = usePendingNotes((item, answerNote) => m.item.mutateAsync({ item, patch: { answerNote } }));
  // 이탈 가드는 옵션을 렌더마다 새로 받는다 — 메모 저장 여부는 마지막 렌더 값, 답 요지는 렌더를 기다리지 않는 지금 값.
  const leaving = useLeaveGuard(unsaved || notes.pending > 0, { flush: notes.flush, stillDirty: () => unsaved || notes.pendingNow() > 0 });

  const day = meetingDayOf(view.meeting);
  usePageTitleParts({ meetingDay: day });
  const goStep = (next: Step) => navigate(stepHref(pathname, search, next));
  const saveInput: SaveInput = { draft, planned, changed, answers };
  const afterSave = () => setDraft((d) => ({ ...d, answers: {} }));
  const heldDay = finishDay(view.meeting, todayInput());
  /** 저장 전 확인: 마친 1:1 은 면담한 날이 있어야 한다. */
  const ready = () => {
    if (!planned && !draft.heldAt) { setProblem(t("meetings.held_needed")); return false; }
    setProblem(null);
    return true;
  };

  const remove = async () => {
    const ok = await confirm({
      title: day ? t("meetings.delete_title_day", { day }) : t("meetings.delete_title"), description: t("meetings.delete_body"),
      confirmLabel: t("meetings.delete"), tone: "danger",
    });
    if (!ok) { return; }
    await m.remove.mutateAsync();
    leaving.current = true; // 지운 면담의 기록은 지킬 것이 없다
    navigate(`/members/${encodeURIComponent(member.id)}?tab=talk`, { replace: true });
    toast.show(t("meetings.deleted"));
  };
  usePageActionHandlers({ "meeting-delete": () => void remove().catch(() => toast.show(t("meetings.delete_failed"), { tone: "danger" })) });

  const saveNote = () => { if (ready()) { m.save.mutate(saveInput, { onSuccess: afterSave }); } };

  /** [1:1 마치기]: 들은 답·메모 저장 → 마치기(held, 적은 줄 넘기기) → 후속. */
  const finish = async () => {
    if (!ready()) { return; }
    await notes.flush().catch(() => undefined);
    m.finish.mutate({ ...saveInput, heldAt: heldDay }, {
      onSuccess: (res) => {
        afterSave();
        toast.show(res.carried > 0 ? t("meetings.oo.finished_carried", { count: res.carried }) : t("meetings.oo.finished"));
        goStep("follow");
      },
    });
  };
  /** 이미 마친 1:1 의 [후속으로]: 바뀐 것이 있으면 저장하고 옮긴다. */
  const toFollow = async () => {
    if (!ready()) { return; }
    setToFollowBusy(true);
    try {
      await notes.flush().catch(() => undefined);
      if (unsaved) { await m.save.mutateAsync(saveInput); afterSave(); }
      goStep("follow");
    } catch {
      // 오류는 m.save.error 로 진행 화면에 보인다.
    } finally {
      setToFollowBusy(false);
    }
  };

  const extract = () => {
    setPhase("masking");
    const timer = window.setTimeout(() => setPhase("extracting"), 1200);
    m.extract.mutate(undefined, { onSettled: () => { window.clearTimeout(timer); setPhase("idle"); } });
  };
  /** [후보 뽑기]: 저장 안 한 메모·답이 있으면 먼저 저장(뽑을 때 같이 보낸다). */
  const saveAndExtract = () => {
    if (!ready()) { return; }
    m.extract.reset();
    void notes.flush().catch(() => undefined);
    if (unsaved) { m.save.mutate(saveInput, { onSuccess: () => { afterSave(); extract(); } }); } else { extract(); }
  };
  const reextract = async () => {
    const pending = view.candidates.some((c) => c.state === "pending");
    const ok = !pending || await confirm({
      title: t("meetings.suggest_again_all"), description: t("meetings.reextract_body"), confirmLabel: t("meetings.suggest_again"), tone: "neutral",
    });
    if (ok) { saveAndExtract(); }
  };

  /** [저장하고 마치기]: 저장 → (안 마쳤으면 마치기) → recorded 로 닫고 들어온 곳으로. */
  const close = async () => {
    if (!ready()) { return; }
    await notes.flush().catch(() => undefined);
    m.close.mutate({ ...saveInput, heldAt: heldDay }, {
      onSuccess: () => {
        leaving.current = true;
        navigate(enteredFrom().href, { state: RESTORE });
        toast.show(t("meetings.oo.closed"));
      },
    });
  };

  /**
   * 피드백 초안을 함께 보는 메모 끝에 — 저장 전 초안(draft)에 붙여 [메모 저장]·마치기로 함께 저장한다. 서버에 바로 쓰지 않으므로
   * 저장 안 한 메모와 엇갈리지 않고, 이탈 가드가 그대로 지킨다. 되돌리기는 그 뒤 메모를 고치지 않았을 때만 되돌린다.
   */
  const insertNote = (text: string) => {
    const before = draft.note;
    const after = appendNote(before, text);
    setDraft((d) => ({ ...d, note: appendNote(d.note, text) }));
    toast.undo(t("meetings.inserted"), () => setDraft((d) => (d.note === after ? { ...d, note: before } : d)));
  };
  const closeFeedback = () => {
    const next = new URLSearchParams(search);
    next.delete("feedback");
    navigate(`${pathname}?${next.toString()}`, { replace: true });
  };

  if (params.get("print") === "1") {
    return <PrintView member={member} view={view} prep={prep} axes={axes.data ?? []} />;
  }

  // 보류·중단: 방금 뽑기의 오류, 없으면 면담에 저장된 것(새로 고친 뒤).
  const hold = holdOf(m.extract.error, view.notes);
  const holdNotice = hold ? (
    <div className="flex flex-col gap-3">
      <HoldNotice held={hold.held} findings={hold.findings} busy={m.extract.isPending} onRetry={extract} />
      <RouterLink href="/settings/pseudonyms" className={`${touchLink} w-fit`}>{t("app.title.pseudonyms")}</RouterLink>
    </div>
  ) : null;
  const errors = (...more: unknown[]) => (
    <div className="flex flex-col gap-3 empty:hidden">
      <SaveError message={problem} />
      <SaveError error={m.save.error} />
      {more.map((error, i) => <SaveError key={i} error={error} />)}
    </div>
  );
  const axisLabel = (key: string) => axes.data?.find((a) => a.key === key)?.label ?? STATE_AXIS_LABEL[key] ?? key;
  const onItem: Parameters<typeof OneOnOneRun>[0]["onItem"] = (item, patch) => m.item.mutate({ item, patch });

  let body: ReactNode;
  if (step === "prep") {
    body = (
      <OneOnOnePrep member={member} view={view} prep={prep} prepLoading={planned && prepQuery.isPending} axes={axes.data ?? []} ratios={ratios}
        talk={talk} talkM={talkM} onItem={onItem} onStart={() => goStep("run")} />
    );
  } else if (step === "run") {
    body = (
      <OneOnOneRun view={view} memberName={member.displayName} draft={draft} onDraft={setDraft} planned={planned} ratios={ratios} axisLabel={axisLabel} onItem={onItem}
        notes={notes.handlers} focusQuote={focusQuote} talk={talk} talkM={talkM}
        noteDirty={changed} onSaveNote={saveNote} saving={m.save.isPending && !toFollowBusy} saved={m.save.isSuccess}
        mainLabel={planned ? t("meetings.oo.finish") : t("meetings.oo.to_follow")} onMain={() => void (planned ? finish() : toFollow())}
        mainLoading={m.finish.isPending || toFollowBusy} notice={errors(m.finish.error)} />
    );
  } else {
    const review = (
      <ReviewStep view={view} axisLabel={axisLabel} axisOptions={(axes.data ?? []).map((a) => ({ value: a.key, label: a.label }))}
        extracting={m.extract.isPending} extractError={hold ? null : m.extract.error} hold={holdNotice}
        busyId={m.decide.isPending ? m.decide.variables?.candidateId ?? null : null}
        decideError={m.decide.isError ? errorMessage(m.decide.error) : null}
        onExtract={saveAndExtract} onReextract={() => void reextract()} onConfirmJoins={() => m.joins.mutate()}
        onDecide={(candidateId, d) => m.decide.mutate({ candidateId, d })}
        onShowInNote={(quote) => { setFocusQuote(quote); goStep("run"); }} onGoRun={() => goStep("run")} />
    );
    body = (
      <OneOnOneFollow view={view} review={review} sharedNote={draft.note} talk={talk} closeLabel={t("meetings.oo.close")}
        onClose={() => void close()} closing={m.close.isPending}
        notice={(
          <>
            {phase !== "idle" ? <p role="status" className="text-sm text-fg-secondary">{phase === "masking" ? t("meetings.masking") : t("meetings.suggesting")}</p> : null}
            {errors(m.close.error)}
          </>
        )} />
    );
  }
  return (
    <Page title={member.displayName} top={<PathBar name={member.displayName} tab="oo" step={[STEP_LABEL[step], day].filter(Boolean).join(" · ")} />}
      kind={MEETING_KIND} ai>
      <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
        <MemberTabs memberId={member.id} active="oo" />
        <RouterLink href={oneOnOneHistoryHref(member.id)} className="pb-2 text-sm text-accent-text hover:underline">{t("members.oo_history")}</RouterLink>
      </div>
      <div className="flex flex-col gap-6">
        <StepTabs view={view} step={step} onStep={goStep} />
        {body}
      </div>
      {params.get("feedback") === "1" ? (
        <FeedbackDraftSheet memberId={member.id} axes={axes.data ?? []} onInsert={async (text) => insertNote(text)} onClose={closeFeedback} />
      ) : null}
    </Page>
  );
}

/** 단계 줄 = 진행 표시 겸 이동(지난 단계는 ✓, 후속에 확인 안 한 수). 진짜 링크로 그리고 그냥 클릭도 기록을 쌓는다(push). */
function StepTabs({ view, step, onStep }: { view: MeetingView; step: Step; onStep: (s: Step) => void }) {
  const t = useT();
  const { pathname, search } = useLocation();
  const pending = pendingCount(view);
  const onClickCapture = (e: MouseEvent<HTMLDivElement>) => {
    const anchor = (e.target as HTMLElement).closest("a");
    if (!anchor || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) { return; }
    const next = STEPS[Array.from(e.currentTarget.querySelectorAll("a")).indexOf(anchor)];
    if (!next) { return; }
    e.preventDefault();
    onStep(next);
  };
  return (
    <div onClickCapture={onClickCapture} className="print:hidden">
      <LinkTabs label={t("meetings.steps")} value={step} items={STEPS.map((s) => ({
        value: s,
        href: stepHref(pathname, search, s),
        count: s === "follow" && pending > 0 ? pending : undefined,
        label: (
          <span className="inline-flex items-center gap-1">
            {stepDone(s, view) ? <><Check className="h-4 w-4" aria-hidden="true" /><span className="sr-only">{`${t("meetings.step_done")} `}</span></> : null}
            {STEP_LABEL[s]}
          </span>
        ),
      }))} />
    </div>
  );
}

/** 인쇄용 보기(?print=1): 준비 중이면 준비의 질문, 마친 면담이면 그때 쓴 질문. */
function PrintView({ member, view, prep, axes }: { member: Member; view: MeetingView; prep: PrepResult | null; axes: AxisCard[] }) {
  const t = useT();
  const { pathname, search } = useLocation();
  const back = new URLSearchParams(search);
  back.delete("print");
  const label = (key: string) => axes.find((a) => a.key === key)?.label ?? key;
  const rows: PrepRow[] = prep?.prep
    ? [...prep.prep.questions, ...prep.prep.observations]
    : view.items.map((it) => ({ scenarioId: it.scenarioId, kind: it.kind, text: it.text, axisLabel: label(it.axisKey), reason: it.reason }));
  const day = meetingDayOf(view.meeting);
  return (
    <PrepPrintView heading={[t("meetings.print_heading", { name: member.displayName }), day].filter(Boolean).join(" ")} context={prep?.context ?? null}
      questions={rows.filter((r) => r.kind !== "D_observe")} observations={rows.filter((r) => r.kind === "D_observe")}
      backTo={back.toString() ? `${pathname}?${back.toString()}` : pathname} />
  );
}
