import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { usePageActionHandlers } from "@/src/app/pageActionsContext";
import { situationSummary } from "@/src/app/titles";
import { errorMessage } from "@/src/shared/api/client";
import { t as tNow, useT } from "@/src/shared/i18n";
import {
  confirmOutcomeJoins, deleteRehearsal, extractOutcome, generateBranches, getRehearsal, lockPrediction,
  rehearsalKeys, requestFeedback, setReasonCheck, saveOutcome, speak, type PredictionHit, type RehearsalView,
} from "@/src/shared/api/rehearsals";
import { todayKeys } from "@/src/shared/api/signals";
import { setImmersive } from "@/src/shared/config/runtime";
import { useMediaQuery } from "@/src/shared/lib/useMediaQuery";
import { Stepper, useConfirm, useToast } from "@forgen-team/ui";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { STEPS } from "./labels";
import { draftOfOutcome, NONE_BRANCH, OutcomeForm, OutcomeSaved, outcomeReady, type OutcomeDraft } from "./OutcomeStep";
import { SpeakStep } from "./SpeakStep";
import { BranchesStep, PredictionStep, SituationStep } from "./Steps";

/** 단계 번호 1~5(주소 `?step=`). */
type Step = 1 | 2 | 3 | 4 | 5;

/** 셸 ← 가 없는 자리(단독판)에서 Page 가 그리는 뒤로 가기 — 그 팀원의 대화 탭. 지금 언어로(그리는 RehearsalScreen 이 useT 를 쓴다). */
function backTo(memberId: string, name: string) {
  return { to: `/members/${encodeURIComponent(memberId)}?tab=talk`, label: tNow("practice.back_member", { name }) };
}

/** /members/:id/practice/:rid?step=1..5 — 연습 5단계. */
export function RehearsalPage() {
  const { id = "", rid = "" } = useParams();
  const t = useT();
  const rehearsal = useQuery({ queryKey: rehearsalKeys.one(rid), queryFn: () => getRehearsal(rid) });
  const back = { to: `/members/${encodeURIComponent(id)}?tab=talk`, label: t("app.nav.members") };
  if (rehearsal.isPending) {
    return <Page title={t("app.title.practice")} back={back} kind="read"><PageSkeleton /></Page>;
  }
  if (rehearsal.isError) {
    return (
      <Page title={t("app.title.practice")} back={back} kind="read">
        <LoadError error={rehearsal.error} notFound={t("practice.not_found_full")} onRetry={() => void rehearsal.refetch()} retrying={rehearsal.isFetching} />
      </Page>
    );
  }
  return <RehearsalScreen urlMemberId={id} view={rehearsal.data} />;
}

/** 갈 수 있는 마지막 단계: 예측 전 2, 갈래 전 3, 갈래가 있으면 5까지. */
function lastStep(v: RehearsalView): Step {
  if (!v.rehearsal.myPredictionAt) { return 2; }
  return v.branches.length === 0 ? 3 : 5;
}

/** 지금 할 단계: 예측 전 2, 갈래 전 3, 결과 전 4, 결과를 적은 뒤 5. */
function currentStep(v: RehearsalView): Step {
  if (!v.rehearsal.myPredictionAt) { return 2; }
  if (v.branches.length === 0) { return 3; }
  return v.rehearsal.outcomeAt ? 5 : 4;
}

/** `?step=` 값 → 단계(없거나 이상하면 지금 할 단계, 못 가는 단계면 갈 수 있는 마지막). */
function stepOf(raw: string | null, v: RehearsalView): Step {
  const n = Number(raw);
  if (!Number.isInteger(n) || n < 1 || n > 5) { return currentStep(v); }
  return Math.min(n, lastStep(v)) as Step;
}

function RehearsalScreen({ view, urlMemberId }: { view: RehearsalView; urlMemberId: string }) {
  const { pathname, search } = useLocation();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const toast = useToast();
  const t = useT();
  const wide = useMediaQuery("(min-width: 1024px)");
  const r = view.rehearsal;
  const m = useRehearsalMutations(r.id);
  const step = stepOf(params.get("step"), view);
  const [branchId, setBranchId] = useState<string | null>(null);
  const [prediction, setPrediction] = useState("");
  const [outcome, setOutcome] = useState<OutcomeDraft>(() => draftOfOutcome(view));
  const [editing, setEditing] = useState(false);
  const chosen = branchId ?? view.branches[0]?.id ?? null;
  const title = t("app.title.practice_of", { situation: situationSummary(r.situation) });

  // 주소의 팀원이 연습의 팀원과 다르면 맞는 주소로.
  const wrongMember = urlMemberId !== r.memberId;
  useEffect(() => {
    if (wrongMember) { navigate(`/members/${encodeURIComponent(r.memberId)}/practice/${encodeURIComponent(r.id)}${search}`, { replace: true }); }
  }, [wrongMember, navigate, r.memberId, r.id, search]);
  // 옛 ?outcome=1 → ?step=5.
  const legacyOutcome = params.get("outcome") === "1";
  useEffect(() => {
    if (!legacyOutcome) { return; }
    const next = new URLSearchParams(params);
    next.delete("outcome");
    next.set("step", "5");
    navigate(`${pathname}?${next.toString()}`, { replace: true });
  }, [legacyOutcome, params, pathname, navigate]);

  useImmersiveOnPhone(!wide && step === 4);

  const goStep = (next: Step) => {
    const q = new URLSearchParams(params);
    q.set("step", String(next));
    navigate(`${pathname}?${q.toString()}`, { replace: true });
  };

  const remove = async () => {
    const ok = await confirm({
      title: t("practice.delete_title", { situation: situationSummary(r.situation) }), description: t("practice.delete_text"),
      confirmLabel: t("practice.delete"), tone: "danger",
    });
    if (!ok) { return; }
    try {
      await m.remove.mutateAsync();
    } catch (error) {
      toast.show(errorMessage(error), { tone: "danger" });
      return;
    }
    navigate(`/members/${encodeURIComponent(r.memberId)}?tab=talk`, { replace: true });
    toast.show(t("practice.deleted"));
  };
  usePageActionHandlers({ "practice-delete": () => void remove() });

  const saved = r.outcomeAt !== null;
  const showSaved = step === 5 && saved && !editing;
  const footer = ((): { label: string; onNext: () => void; disabled?: boolean; loading?: boolean } => {
    if (step === 1) { return { label: t("practice.next.prediction"), onNext: () => goStep(2) }; }
    if (step === 2) {
      const toBranches = () => { goStep(3); if (view.branches.length === 0) { m.branches.mutate(); } };
      return {
        label: t("practice.next.branches"), loading: m.lock.isPending, disabled: !r.myPredictionAt && !prediction.trim(),
        onNext: () => (r.myPredictionAt ? toBranches() : m.lock.mutate(prediction, { onSuccess: toBranches })),
      };
    }
    if (step === 3) { return { label: t("practice.next.speak"), onNext: () => goStep(4), disabled: view.branches.length === 0 }; }
    if (step === 4) { return { label: t("practice.next.outcome"), onNext: () => goStep(5) }; }
    if (showSaved) { return { label: t("practice.next.edit"), onNext: () => setEditing(true) }; }
    return {
      label: saved ? t("practice.next.save_edit") : t("practice.next.save"), loading: m.outcome.isPending, disabled: view.branches.length === 0 || !outcomeReady(outcome),
      onNext: () => {
        if (outcome.hit === "") { return; }
        m.outcome.mutate(
          { actualReaction: outcome.actual, actualBranchId: outcome.branch === NONE_BRANCH ? null : outcome.branch, myPrediction: outcome.hit },
          { onSuccess: () => setEditing(false) },
        );
      },
    };
  })();

  if (wrongMember || legacyOutcome) {
    return <Page title={title} back={backTo(r.memberId, view.memberName)} kind="read"><PageSkeleton /></Page>;
  }

  let body;
  if (step === 1) {
    body = <SituationStep view={view} />;
  } else if (step === 2) {
    body = <PredictionStep view={view} text={prediction} onText={setPrediction} error={m.lock.isError ? errorMessage(m.lock.error) : null} />;
  } else if (step === 3) {
    body = <BranchesStep view={view} m={m} chosen={chosen} onChoose={setBranchId} />;
  } else if (step === 4) {
    body = <SpeakStep view={view} m={m} branchId={chosen} onChoose={setBranchId} />;
  } else if (showSaved) {
    body = <OutcomeSaved view={view} m={m} />;
  } else {
    body = <OutcomeForm view={view} draft={outcome} onDraft={setOutcome} />;
  }
  return (
    <Page title={title} back={backTo(r.memberId, view.memberName)} kind="read" ai>
      <Stepper steps={STEPS.map((key) => t(key))} current={step - 1} onPrevious={() => goStep((step - 1) as Step)}
        nextLabel={footer.label} onNext={footer.onNext} nextDisabled={footer.disabled} nextLoading={footer.loading}>
        {body}
        {step === 5 && !showSaved && m.outcome.isError ? <p role="alert" className="mt-2 text-sm text-danger">{errorMessage(m.outcome.error)}</p> : null}
      </Stepper>
    </Page>
  );
}

/** 폰에서 말하기 연습 단계만 셸 몰입 모드. 떠날 때 끈다. */
function useImmersiveOnPhone(on: boolean) {
  useEffect(() => {
    if (!on) { return; }
    setImmersive(true);
    return () => setImmersive(false);
  }, [on]);
}

export type RehearsalMutations = ReturnType<typeof useRehearsalMutations>;

function useRehearsalMutations(id: string) {
  const queryClient = useQueryClient();
  const put = (v: RehearsalView) => queryClient.setQueryData(rehearsalKeys.one(id), v);
  const refresh = () => queryClient.invalidateQueries({ queryKey: rehearsalKeys.one(id) });
  const lock = useMutation({ mutationFn: (text: string) => lockPrediction(id, text), onSuccess: put });
  const branches = useMutation({ mutationFn: () => generateBranches(id), onSuccess: put, onError: refresh });
  const say = useMutation({ mutationFn: (v: { branchId: string; text: string }) => speak(id, v.branchId, v.text), onSuccess: put });
  const feedback = useMutation({ mutationFn: (branchId: string) => requestFeedback(id, branchId), onSuccess: put });
  const reason = useMutation({ mutationFn: (v: { branchId: string; gave: boolean }) => setReasonCheck(id, v.branchId, v.gave), onSuccess: put });
  const extract = useMutation({
    mutationFn: () => extractOutcome(id),
    onSuccess: async (v) => { put(v); await queryClient.invalidateQueries({ queryKey: todayKeys.all }); },
    onError: refresh,
  });
  const outcome = useMutation({
    mutationFn: (v: { actualReaction: string; actualBranchId: string | null; myPrediction: PredictionHit }) => saveOutcome(id, v),
    onSuccess: async (v) => {
      put(v);
      await queryClient.invalidateQueries({ queryKey: rehearsalKeys.list });
      await queryClient.invalidateQueries({ queryKey: todayKeys.all });
      extract.mutate();
    },
  });
  const joins = useMutation({ mutationFn: () => confirmOutcomeJoins(id), onSuccess: put });
  const remove = useMutation({
    mutationFn: () => deleteRehearsal(id),
    onSuccess: async () => {
      queryClient.removeQueries({ queryKey: rehearsalKeys.one(id) });
      await queryClient.invalidateQueries({ queryKey: rehearsalKeys.list });
      await queryClient.invalidateQueries({ queryKey: todayKeys.all });
    },
  });
  return { lock, branches, say, feedback, reason, outcome, extract, joins, remove };
}
