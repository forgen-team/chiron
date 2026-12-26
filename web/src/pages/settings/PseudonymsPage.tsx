import { useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  addException, addPseudonym, deleteException, deletePseudonym, dismissMasked, getPseudonyms, listAICalls, pseudonymKeys,
  type AICall, type MaskedWord, type PseudonymCreate, type PseudonymEntry, type PseudonymKind,
} from "@/src/shared/api/pseudonyms";
import { useClaudeStatus } from "@/src/app/ClaudeStatusBanner";
import { statusMessage, statusSteps } from "@/src/shared/api/client";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { kstDateTime } from "@/src/shared/lib/format";
import { Button, EmptyState, List, ListRow, ListSkeleton, Section, Select, Sheet, Skeleton, TextField, useConfirm, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { RowMenu, type RowMenuItem } from "@/src/shared/ui/RowMenu";
import { armFocusAfterRemoval } from "@/src/shared/lib/focusAfterRemoval";

const KIND_LABEL: Record<PseudonymKind, MessageKey> = {
  person: "settings.pseudonyms.kind.person", org: "settings.pseudonyms.kind.org", team: "settings.pseudonyms.kind.team",
  project: "settings.pseudonyms.kind.project", customer: "settings.pseudonyms.kind.customer", place: "settings.pseudonyms.kind.place",
  other: "settings.pseudonyms.kind.other",
};

const CALL_STATUS: Record<AICall["status"], MessageKey> = {
  ok: "settings.pseudonyms.call.ok", failed: "settings.pseudonyms.call.failed", held: "settings.pseudonyms.call.held", blocked: "settings.pseudonyms.call.blocked",
  pending: "settings.pseudonyms.call.pending", interrupted: "settings.pseudonyms.call.interrupted",
};

type T = ReturnType<typeof useT>;

/** 설정 › 가명 처리: 가릴 이름(식별자 추가는 `?new=1` 시트) · 이름이 아닌 낱말 · 보낸 기록. */
export function PseudonymsPage() {
  // 배너의 "연결 확인"으로 왔을 때 바로 보이게: 못 쓰는 동안은 맨 위, 연결돼 있으면 맨 아래.
  const down = useClaudeStatus().data?.claude.ready === false;
  const t = useT();
  return (
    <Page title={t("app.title.pseudonyms")} back={{ to: "/settings", label: t("app.nav.settings") }} kind="read">
      {down ? <ClaudeConnection /> : null}
      <Dictionary />
      <SendLog />
      {down ? null : <ClaudeConnection />}
    </Page>
  );
}

/**
 * Claude 연결 상태와, 못 쓸 때의 조치 순서(운영 조치·환경 변수·내부 주소는 여기에만 둔다 — 배너는 이쪽으로 이어 준다).
 * 가명 처리 화면의 "보낸 기록"과 같은 곳: AI 로 나가는 길의 상태.
 */
function ClaudeConnection() {
  const status = useClaudeStatus();
  const t = useT();
  if (status.isPending) { return null; }
  if (status.isError) {
    return <Section title={t("settings.pseudonyms.claude")}><LoadError compact what={t("settings.pseudonyms.claude_what")} error={status.error} onRetry={() => void status.refetch()} retrying={status.isFetching} /></Section>;
  }
  const { claude } = status.data;
  const message = statusMessage(status.data);
  const steps = statusSteps(status.data);
  const ready = claude.version ? t("settings.pseudonyms.claude_ready_version", { version: claude.version }) : t("settings.pseudonyms.claude_ready");
  const state = claude.ready ? ready : message || t("settings.pseudonyms.claude_down");
  return (
    <Section title={t("settings.pseudonyms.claude")} description={state}>
      {!claude.ready && steps.length > 0 ? (
        <ol aria-label={t("settings.pseudonyms.claude_steps")} className="list-decimal pl-6 text-sm">
          {steps.map((step) => <li key={step}>{step}</li>)}
        </ol>
      ) : null}
    </Section>
  );
}

function Dictionary() {
  const queryClient = useQueryClient();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const dict = useQuery({ queryKey: pseudonymKeys.dict, queryFn: getPseudonyms });
  const confirm = useConfirm();
  const toast = useToast();
  const t = useT();
  const refresh = () => queryClient.invalidateQueries({ queryKey: pseudonymKeys.dict });
  const remove = useMutation({
    mutationFn: (e: PseudonymEntry) => deletePseudonym(e.id),
    onSuccess: async (_, e) => { await refresh(); if (e.slack) { toast.show(t("settings.pseudonyms.slack_removed")); } },
  });
  // 낱말을 빼는 건 되돌릴 수 있다: 바로 빼고, 되돌리기는 같은 낱말을 다시 넣는다.
  const reexcept = useMutation({ mutationFn: (word: string) => addException(word), onSuccess: refresh });
  const unexcept = useMutation({
    mutationFn: (x: { id: string; word: string }) => deleteException(x.id),
    onSuccess: async (_, x) => { await refresh(); toast.undo(t("settings.pseudonyms.word_removed", { word: x.word }), () => reexcept.mutate(x.word)); },
  });
  async function askRemove(entry: PseudonymEntry) {
    if (!(await confirm({
      title: t("settings.pseudonyms.remove_title", { surface: entry.surface }),
      description: t("settings.pseudonyms.remove_desc"),
      confirmLabel: t("settings.remove"),
      tone: "danger",
    }))) { return; }
    remove.mutate(entry);
  }
  if (dict.isPending) {
    return <div aria-busy="true" aria-label={t("common.loading")} className="flex flex-col gap-6"><Skeleton lines={2} /><ListSkeleton rows={3} /></div>;
  }
  if (dict.isError) {
    return <LoadError what={t("settings.pseudonyms.names_what")} error={dict.error} onRetry={() => void dict.refetch()} retrying={dict.isFetching} />;
  }
  return (
    <>
      <EntryGroups entries={dict.data.entries.filter((e) => !e.slack)} onRemove={(e) => void askRemove(e)}
        footer={<SlackGroups entries={dict.data.entries.filter((e) => e.slack)} onRemove={(e) => void askRemove(e)} />}
        action={<Button asChild variant="ghost" size="sm"><RouterLink href="/settings/pseudonyms?new=1">{t("settings.pseudonyms.add")}</RouterLink></Button>}>
        <SaveError error={remove.error} />
      </EntryGroups>
      <MaskedWords words={dict.data.masked} />
      <Section title={t("settings.pseudonyms.not_names")}>
        {dict.data.exceptions.length === 0 ? <EmptyState title={t("settings.none_yet")} /> : (
          <List aria-label={t("settings.pseudonyms.not_names_list")}>
            {dict.data.exceptions.map((x) => (
              <ListRow key={x.id} title={x.word}
                trailing={<Button variant="ghost" size="sm" aria-label={t("settings.pseudonyms.remove_word", { word: x.word })} onClick={(e) => { armFocusAfterRemoval(e.currentTarget); unexcept.mutate({ id: x.id, word: x.word }); }}>{t("settings.remove")}</Button>} />
            ))}
          </List>
        )}
        <SaveError error={unexcept.error ?? reexcept.error} className="mt-2" />
      </Section>
      {params.get("new") === "1" ? <AddSheet entries={dict.data.entries} onClose={() => navigate("/settings/pseudonyms", { replace: true })} /> : null}
    </>
  );
}

function groupTitle(token: string, head: PseudonymEntry, t: T): string {
  if (head.memberName) { return t("settings.pseudonyms.group_member", { token, name: head.memberName }); }
  return t("settings.pseudonyms.group_kind", { token, kind: t(token === "⟦ME⟧" ? "settings.pseudonyms.my_name" : KIND_LABEL[head.kind]) });
}

/** 가릴 이름: 토큰(같은 대상) 하나가 한 행, 행 안에 그 대상의 표기들. 자동으로 들어온 표기는 뺄 수 없다. */
function EntryGroups({ entries, onRemove, action, footer, children }: {
  entries: PseudonymEntry[]; onRemove: (e: PseudonymEntry) => void; action: ReactNode; footer?: ReactNode; children: ReactNode;
}) {
  const tokens = [...new Set(entries.map((e) => e.token))];
  const t = useT();
  return (
    <Section title={t("settings.pseudonyms.names")} action={action}>
      <div className="flex flex-col gap-4">
        {children}
        {tokens.length === 0 ? <EmptyState title={t("settings.none_yet")} description={t("settings.pseudonyms.names_empty_desc")}
          action={<Button asChild variant="secondary"><RouterLink href="/settings/pseudonyms?new=1">{t("settings.pseudonyms.add")}</RouterLink></Button>} /> : (
          <List aria-label={t("settings.pseudonyms.names_list")}>
            {tokens.map((token) => {
              const group = entries.filter((e) => e.token === token);
              const removable: RowMenuItem[] = group.filter((e) => !e.auto).map((e) => ({ key: e.id, label: t("settings.pseudonyms.remove_title", { surface: e.surface }), danger: true, leaves: true, onSelect: () => onRemove(e) }));
              return (
                <ListRow key={token} title={groupTitle(token, group[0], t)} metaLines={2}
                  meta={group.map((e) => (e.auto ? t("settings.pseudonyms.auto", { surface: e.surface }) : e.surface)).join(" · ")}
                  trailing={removable.length > 0 ? <RowMenu label={t("settings.more_of", { name: token })} items={removable} /> : undefined} />
              );
            })}
          </List>
        )}
        {footer}
      </div>
    </Section>
  );
}

/**
 * '슬랙에서 자동'(슬랙 사람 목록 → 사전): 사람이 많아 접어 둔다. 표기마다 뺄 수 있고, 뺀 표기는 다음 수집에도 다시 넣지 않는다.
 */
function SlackGroups({ entries, onRemove }: { entries: PseudonymEntry[]; onRemove: (e: PseudonymEntry) => void }) {
  const t = useT();
  const tokens = [...new Set(entries.map((e) => e.token))];
  if (tokens.length === 0) { return null; }
  return (
    <details className="border border-line">
      <summary className="min-h-touch cursor-pointer px-3 py-2 text-sm text-fg">{t("settings.pseudonyms.slack_people", { count: tokens.length })}</summary>
      <List aria-label={t("settings.pseudonyms.slack_people_list")} className="px-3">
        {tokens.map((token) => {
          const group = entries.filter((e) => e.token === token);
          const items: RowMenuItem[] = group.map((e) => ({ key: e.id, label: t("settings.pseudonyms.remove_title", { surface: e.surface }), danger: true, leaves: true, onSelect: () => onRemove(e) }));
          return (
            <ListRow key={token} title={t("settings.pseudonyms.group_slack", { token })} metaLines={2} meta={group.map((e) => e.surface).join(" · ")}
              trailing={<RowMenu label={t("settings.more_of", { name: token })} items={items} />} />
          );
        })}
      </List>
    </details>
  );
}

/** 가린 낱말: 사전에 없어 ⟦X1⟧ 로 가려 보낸 낱말. 이름으로 등록하거나 '이름이 아니에요'로 돌리면 목록에서 빠진다. */
function MaskedWords({ words }: { words: MaskedWord[] }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const refresh = () => queryClient.invalidateQueries({ queryKey: pseudonymKeys.dict });
  const asName = useMutation({
    mutationFn: (word: string) => addPseudonym({ kind: "person", surface: word }),
    onSuccess: async (_, word) => { await refresh(); toast.show(t("settings.pseudonyms.masked_named", { word })); },
  });
  const notName = useMutation({
    mutationFn: (word: string) => addException(word),
    onSuccess: async (_, word) => { await refresh(); toast.show(t("settings.pseudonyms.masked_excepted", { word })); },
  });
  const dismiss = useMutation({ mutationFn: (word: string) => dismissMasked(word), onSuccess: refresh });
  const busy = asName.isPending || notName.isPending || dismiss.isPending;
  return (
    <Section title={t("settings.pseudonyms.masked")}>
      {words.length === 0 ? <EmptyState title={t("settings.pseudonyms.masked_empty")} /> : (
        <List aria-label={t("settings.pseudonyms.masked_list")}>
          {words.map((w) => (
            <ListRow key={w.word} title={w.word} meta={t("settings.pseudonyms.masked_meta", { times: w.seen, at: kstDateTime(w.lastAt) })}
              trailing={(
                <div className="flex flex-wrap items-center gap-1">
                  <Button variant="ghost" size="sm" disabled={busy} onClick={(e) => { armFocusAfterRemoval(e.currentTarget); asName.mutate(w.word); }}>{t("settings.pseudonyms.masked_name")}</Button>
                  <Button variant="ghost" size="sm" disabled={busy} onClick={(e) => { armFocusAfterRemoval(e.currentTarget); notName.mutate(w.word); }}>{t("settings.pseudonyms.masked_not_name")}</Button>
                  <RowMenu label={t("settings.pseudonyms.masked_more", { word: w.word })}
                    items={[{ key: "dismiss", label: t("settings.pseudonyms.masked_dismiss"), leaves: true, onSelect: () => dismiss.mutate(w.word) }]} />
                </div>
              )} />
          ))}
        </List>
      )}
      <SaveError error={asName.error ?? notName.error ?? dismiss.error} className="mt-2" />
    </Section>
  );
}

/** 식별자 추가 시트(`?new=1`). */
function AddSheet({ entries, onClose }: { entries: PseudonymEntry[]; onClose: () => void }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const [kind, setKind] = useState<PseudonymKind | "self">("person");
  const [surface, setSurface] = useState("");
  const [token, setToken] = useState("");
  const tokens = [...new Map(entries.map((e) => [e.token, e])).values()];
  const add = useMutation({
    mutationFn: (input: PseudonymCreate) => addPseudonym(input),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: pseudonymKeys.dict }); onClose(); toast.show(t("settings.pseudonyms.added")); },
  });
  const submit = (e?: FormEvent) => {
    e?.preventDefault();
    add.mutate(kind === "self" ? { kind: "person", surface, self: true } : { kind, surface, token: token || undefined });
  };
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t("settings.pseudonyms.add")} desktop="dialog"
      footer={(
        <>
          <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="primary" loading={add.isPending} disabled={surface.trim().length < 2} onClick={() => submit()}>{t("settings.pseudonyms.add")}</Button>
        </>
      )}>
      <form aria-label={t("settings.pseudonyms.add")} onSubmit={submit} className="flex flex-col gap-4">
        <Select label={t("settings.pseudonyms.kind")} value={kind} onValueChange={(v) => setKind(v as PseudonymKind | "self")}
          options={[...Object.entries(KIND_LABEL).map(([k, label]) => ({ value: k, label: t(label) })), { value: "self", label: t("settings.pseudonyms.my_name") }]} />
        <TextField label={t("settings.pseudonyms.surface")} description={t("settings.pseudonyms.surface_hint")} required showRequiredIndicator value={surface} onValueChange={({ value }) => setSurface(value)}
          inputProps={{ minLength: 2, maxLength: 60 }} />
        <Select label={t("settings.pseudonyms.same_as")} value={token} disabled={kind === "self"} onValueChange={setToken}
          options={[{ value: "", label: t("settings.pseudonyms.new_token") }, ...tokens.map((e) => ({ value: e.token, label: `${e.token} ${e.memberName ?? e.surface}` }))]} />
        <SaveError error={add.error} />
      </form>
    </Sheet>
  );
}

/**
 * 보낸 기록: 보낸 글은 가명본 그대로. 보류·중단은 아무것도 보내지 않았다는 기록만.
 * 행은 보내기 전에 먼저 쓰이므로, 보내는 도중 서버가 멈춘 행은 "결과 모름(중단됨)"으로 남는다.
 */
function SendLog() {
  const t = useT();
  const calls = useQuery({ queryKey: pseudonymKeys.calls, queryFn: () => listAICalls() });
  let body: ReactNode;
  if (calls.isPending) {
    body = <div aria-busy="true" aria-label={t("common.loading")}><ListSkeleton rows={3} /></div>;
  } else if (calls.isError) {
    body = <LoadError compact what={t("settings.pseudonyms.log_what")} error={calls.error} onRetry={() => void calls.refetch()} retrying={calls.isFetching} />;
  } else if (calls.data.length === 0) {
    body = <EmptyState title={t("settings.pseudonyms.log_empty")} />;
  } else {
    body = (
      <List aria-label={t("settings.pseudonyms.log_list")}>
        {calls.data.map((c) => (
          <li key={c.id} className="border-b border-line py-3 text-sm last:border-b-0">
            <details>
              <summary className="min-h-touch cursor-pointer text-fg">
                {kstDateTime(c.createdAt)} · {c.purpose === "extract" ? t("settings.pseudonyms.purpose_extract") : c.purpose} · {c.status in CALL_STATUS ? t(CALL_STATUS[c.status]) : c.status}{c.errorCode ? ` (${c.errorCode})` : ""}
              </summary>
              {c.sentText ? <pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap text-xs text-fg">{c.sentText}</pre> : <p className="mt-1 text-xs text-fg-muted">{t("settings.pseudonyms.nothing_sent")}</p>}
              {c.responseText ? <pre className="mt-2 max-h-60 overflow-auto whitespace-pre-wrap text-xs text-fg-secondary">{c.responseText}</pre> : null}
            </details>
          </li>
        ))}
      </List>
    );
  }
  return <Section title={t("settings.pseudonyms.log")}>{body}</Section>;
}
