import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { errorMessage } from "@/src/shared/api/client";
import {
  confidenceText, cxKeys, decideCXFeedback, KIND_LABEL, KINDS,
  type CXDecision, type CXFeature, type CXFeedback, type CXKind,
} from "@/src/shared/api/cx";
import { t, useT } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { quoted } from "@/src/shared/lib/quote";
import { Button, ReviewCard, Select, useToast, type ReviewStatus } from "@forgen-team/ui";
import { touchLink } from "@/src/shared/ui/links";
import { PRLinks } from "./ResultLines";

/**
 * CX 글 ↔ 기능 후보: 근거 후보 화면과 같은 부품(키트 ReviewCard — 승인·고쳐서 승인·버림·되돌리기).
 * 근거 = 슬랙 원문 링크 + 후보 기능의 PR 링크 + AI 까닭, 확신도는 후보 머리에. 판단한 장은 목록에 남겨 되돌릴 수 있다.
 */
export function FeedbackQueue({ items, features }: { items: CXFeedback[]; features: CXFeature[] }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const [shown, setShown] = useState(items);
  const [editing, setEditing] = useState<string | null>(null);
  const decide = useMutation({
    mutationFn: (v: { id: string; d: CXDecision }) => decideCXFeedback(v.id, v.d),
    onSuccess: async (updated) => {
      setShown((list) => list.map((f) => (f.id === updated.id ? updated : f)));
      setEditing(null);
      // 지금 목록은 판단한 장을 남겨 두려고 다시 부르지 않는다. 다른 목록·결과는 다음에 열 때 다시.
      await queryClient.invalidateQueries({ queryKey: cxKeys.all, refetchType: "none" });
    },
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  return (
    <ul role="list" aria-label={t("feedback.queue")} className="flex flex-col gap-3">
      {shown.map((f) => (
        <li key={f.id}>
          <ReviewCard title={cardTitle(f)} status={statusOf(f)} evidence={<Evidence f={f} />}
            approveBlockedReason={approvable(f) ? undefined : t("feedback.approve_blocked")}
            onApprove={() => decide.mutate({ id: f.id, d: { action: "approve" } })}
            onEditApprove={() => setEditing(f.id)}
            onDiscard={() => decide.mutate({ id: f.id, d: { action: "discard" } })}
            onUndo={() => decide.mutate({ id: f.id, d: { action: "undo" } })} />
          {editing === f.id && f.state === "pending" ? (
            <EditForm f={f} features={features} busy={decide.isPending}
              onCancel={() => setEditing(null)} onSave={(d) => decide.mutate({ id: f.id, d })} />
          ) : null}
        </li>
      ))}
    </ul>
  );
}

function statusOf(f: CXFeedback): ReviewStatus {
  if (f.state === "pending") { return "pending"; }
  return f.state === "discarded" ? "discarded" : "approved";
}

function approvable(f: CXFeedback): boolean {
  const k = f.suggestion?.kind;
  return Boolean(k && k !== "none");
}

/** 머리: 확정했으면 확정한 것, 아니면 AI 후보(종류 · 기능 · 확신도). 지금 언어로(그리는 FeedbackQueue 가 useT 를 쓴다). */
function cardTitle(f: CXFeedback): string {
  if (f.state === "approved" || f.state === "edited") {
    return `${f.kind ? KIND_LABEL[f.kind] : ""} · ${f.featureTitle ?? t("feedback.no_feature")}${f.state === "edited" ? t("feedback.edited") : ""}`;
  }
  const s = f.suggestion;
  if (!s || !s.kind) { return t("feedback.no_ai"); }
  return `${KIND_LABEL[s.kind]} · ${s.featureTitle ?? t("feedback.no_feature")} · ${confidenceText(s.confidence)}`;
}

function Evidence({ f }: { f: CXFeedback }) {
  const t = useT();
  const links = f.state === "pending" ? f.suggestion?.prLinks ?? [] : f.prLinks;
  return (
    <div className="flex flex-col gap-1 text-sm">
      <p className="text-fg">{quoted(f.text ?? t("feedback.text_gone"))}</p>
      <p className="text-xs text-fg-secondary">{kstDate(f.postedAt)}{f.suggestion?.reason ? ` · AI: ${f.suggestion.reason}` : ""}</p>
      <span className="flex flex-wrap gap-x-3">
        <a className={touchLink} href={f.permalink} target="_blank" rel="noopener noreferrer">{t("feedback.slack_original")}</a>
        <PRLinks links={links} />
      </span>
    </div>
  );
}

/** 고쳐서 승인: 종류(네 가지)와 기능(없음 가능)을 고른다. 출시 전 글은 서버가 막는다. */
function EditForm({ f, features, busy, onCancel, onSave }: {
  f: CXFeedback; features: CXFeature[]; busy: boolean; onCancel: () => void; onSave: (d: CXDecision) => void;
}) {
  const t = useT();
  const s = f.suggestion;
  const [kind, setKind] = useState<CXKind>(s?.kind && s.kind !== "none" ? s.kind : "question");
  const [feature, setFeature] = useState<string>(s?.featureId ?? "");
  const released = features.filter((x) => x.releasedAt <= f.postedAt);
  const submit = (e: FormEvent) => { e.preventDefault(); onSave({ action: "edit", kind, featureId: feature || null }); };
  return (
    <form aria-label={t("feedback.edit_approve")} onSubmit={submit} className="mt-2 flex flex-col gap-3 border border-line p-3">
      <Select label={t("feedback.kind")} value={kind} onValueChange={(v) => setKind(v as CXKind)} options={KINDS.map((k) => ({ value: k, label: KIND_LABEL[k] }))} />
      <Select label={t("feedback.feature")} description={t("feedback.feature_help")} value={feature} onValueChange={setFeature}
        options={[{ value: "", label: t("feedback.no_specific_feature") }, ...released.map((x) => ({ value: x.id, label: x.title }))]} />
      <div className="flex gap-2">
        <Button type="submit" variant="secondary" loading={busy}>{t("feedback.edit_approve")}</Button>
        <Button variant="ghost" onClick={onCancel}>{t("common.cancel")}</Button>
      </div>
    </form>
  );
}
