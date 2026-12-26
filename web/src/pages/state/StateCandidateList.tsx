import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { reviewKeys } from "@/src/shared/api/review";
import { todayKeys } from "@/src/shared/api/signals";
import { confirmCandidate, discardCandidate, undoStateCandidate, type BasisMode, type StateCandidate } from "@/src/shared/api/state";
import { Button, Section, TextField } from "@forgen-team/ui";
import { Radio } from "@/src/shared/ui/Radio";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useT } from "@/src/shared/i18n";
import { MODE_TEXT, STATE_AXIS_SHORT } from "./labels";
import { LevelPicker } from "./StateCheckForm";

/** 면담 기록 화면(meetings.StateCandidate)과 상태 화면(state.StateCandidate)이 함께 쓰는 필드. */
type CandidateLike = Pick<StateCandidate, "id" | "axisKey" | "quote" | "quoteKind" | "statedLevel" | "state">;

/**
 * 상태 후보 승인. AI 는 축 + 인용만 낸다 — 단계는 늘 비어 있고 사용자가 1~5 또는 모름을 고른다.
 * 본인이 숫자를 말한 경우(statedLevel)도 미리 고르지 않고 옆에 보이기만 한다. 확정하기 전에는 그래프·신호·배분 어디에도 쓰이지 않는다.
 * 판단한 후보는 아래에 남겨 [되돌리기] 를 보인다(근거 후보 카드와 같다).
 */
export function StateCandidateList({ memberId, candidates, onDecided }: { memberId: string; candidates: CandidateLike[]; onDecided?: () => void }) {
  const t = useT();
  const pending = candidates.filter((c) => c.state === "pending");
  const decided = candidates.filter((c) => c.state !== "pending");
  const refresh = useRefresh(memberId, onDecided);
  return (
    <>
      {pending.length > 0 ? (
        <Section headingLevel={3} title={t("state.candidates", { count: pending.length })} description={t("state.candidates_help")}>
          <div className="border-y border-line">
            {pending.map((c) => <CandidateRow key={c.id} candidate={c} refresh={refresh} />)}
          </div>
        </Section>
      ) : null}
      {decided.length > 0 ? (
        <Section headingLevel={3} title={t("state.candidates_checked", { count: decided.length })}>
          <div className="border-y border-line">
            {decided.map((c) => <DecidedRow key={c.id} candidate={c} refresh={refresh} />)}
          </div>
        </Section>
      ) : null}
    </>
  );
}

/** 판단·되돌린 뒤: 이 팀원의 상태 화면 · 근거 후보 목록 · 오늘의 후보 수를 다시 부른다. */
function useRefresh(memberId: string, onDecided?: () => void) {
  const queryClient = useQueryClient();
  return async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["state", memberId] }),
      queryClient.invalidateQueries({ queryKey: reviewKeys.all }),
      queryClient.invalidateQueries({ queryKey: todayKeys.all }),
    ]);
    onDecided?.();
  };
}

function axisText(c: CandidateLike) { return STATE_AXIS_SHORT[c.axisKey] ?? c.axisKey; }

function CandidateRow({ candidate, refresh }: { candidate: CandidateLike; refresh: () => Promise<void> }) {
  const t = useT();
  /** undefined = 아직 안 고름, null = 모름 */
  const [level, setLevel] = useState<number | null | undefined>(undefined);
  const [note, setNote] = useState(candidate.quote);
  const [mode, setMode] = useState<BasisMode>(candidate.quoteKind === "self_report" ? "said" : "did");
  const confirm = useMutation({
    mutationFn: () => confirmCandidate(candidate.id, { level: level ?? null, basisNote: note.trim(), basisMode: mode }),
    onSuccess: refresh,
  });
  const discard = useMutation({ mutationFn: () => discardCandidate(candidate.id), onSuccess: refresh });
  const axis = axisText(candidate);
  const error = confirm.error ?? discard.error;
  return (
    <article aria-label={t("state.candidate_of", { axis })} className="flex flex-col gap-3 border-b border-line py-4 text-sm last:border-b-0">
      <p className="text-fg">{t("state.candidate_ask", { quote: candidate.quote, axis })}
        {candidate.statedLevel ? <span className="text-fg-secondary"> {t("state.candidate_stated", { level: candidate.statedLevel })}</span> : null}
      </p>
      <LevelPicker id={`lvl-${candidate.id}`} axis={candidate.axisKey} level={level} onPick={setLevel} />
      <TextField label={<span className="sr-only">{t("state.note")}</span>} value={note} onValueChange={({ value }) => setNote(value)} inputProps={{ maxLength: 200 }} />
      <div className="flex flex-wrap items-center gap-3">
        {(["said", "did"] as const).map((m) => (
          <Radio key={m} className="gap-2" name={`mode-${candidate.id}`} label={MODE_TEXT[m]} checked={mode === m} onChange={() => setMode(m)} />
        ))}
        <span className="ml-auto flex gap-2">
          <Button variant="secondary" disabled={level === undefined || !note.trim()} loading={confirm.isPending} onClick={() => confirm.mutate()}>{t("state.approve")}</Button>
          <Button variant="ghost" loading={discard.isPending} onClick={() => discard.mutate()}>{t("state.discard")}</Button>
        </span>
      </div>
      <SaveError error={error} />
    </article>
  );
}

/** 판단한 후보: 상태 글자 + [되돌리기]. */
function DecidedRow({ candidate, refresh }: { candidate: CandidateLike; refresh: () => Promise<void> }) {
  const t = useT();
  const undo = useMutation({ mutationFn: () => undoStateCandidate(candidate.id), onSuccess: refresh });
  const axis = axisText(candidate);
  return (
    <article aria-label={t("state.candidate_of", { axis })} className="flex flex-col gap-2 border-b border-line py-4 text-sm last:border-b-0">
      <p className="text-fg">{t("state.candidate_line", { quote: candidate.quote, axis })}</p>
      <div className="flex items-center gap-2">
        <span className="text-fg-secondary">{candidate.state === "confirmed" ? t("state.approved") : t("state.discarded")}</span>
        <Button variant="ghost" size="sm" loading={undo.isPending} onClick={() => undo.mutate()}>{t("state.undo")}</Button>
      </div>
      <SaveError error={undo.error} />
    </article>
  );
}
