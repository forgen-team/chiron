import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button, ListSkeleton, Section, Select, TextField, useToast } from "@forgen-team/ui";
import {
  addGrowthNote, deleteGrowthNote, getGrowth, growthKeys, setGrowthGoal, GROWTH_KINDS,
  type Growth, type GrowthItem, type GrowthKind,
} from "@/src/shared/api/growth";
import { errorMessage } from "@/src/shared/api/client";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SourceMark } from "@/src/shared/ui/SourceMark";

/**
 * 성장 기록 탭(v5 ⑦, 시안 growth()): 왼쪽 '이번 분기 목표' 패널 — 제목 = 목표(밀어줄 방향) · '이번 분기' · 마크다운 복사,
 * 그 아래 설명 한 줄, 칸 셋(받은 감사 · 해낸 것 · 어려웠던 것). 오른쪽 '기록 더하기'(있었던 일 · 칸 · 더하기).
 * 이번 분기 목표가 없으면 사람 탭의 밀어줄 방향을 보여 주고, 고치면 이번 분기 목표로 남는다.
 * 마크다운은 클립보드에만 넣는다(밖으로 보내지 않음). 점수·팀원 간 비교는 없다.
 */

const KIND_LABEL: Record<GrowthKind, MessageKey> = {
  thx: "members.growth.kind.thx",
  did: "members.growth.kind.did",
  hard: "members.growth.kind.hard",
};

/** 기록 더하기의 칸 순서(시안 그대로: 해낸 것 · 받은 감사 · 어려웠던 것). */
const ADD_ORDER: readonly GrowthKind[] = ["did", "thx", "hard"];

/** YYYY-MM-DD → M/D(시안 날짜 꼴). */
export function slashDay(day: string): string {
  const [, m, d] = day.split("-");
  return m && d ? `${Number(m)}/${Number(d)}` : day;
}

/** 보이는 제목·설명: 이번 분기 목표 → 밀어줄 방향 → '아직 성장 목표 없음'. */
type Headline = { title: string; body: string; fromPush: boolean; empty: boolean };

function useHeadline(growth: Growth): Headline {
  const t = useT();
  if (growth.goal) { return { title: growth.goal.title, body: growth.goal.body, fromPush: false, empty: false }; }
  if (growth.push) { return { title: growth.push.title, body: growth.push.body, fromPush: true, empty: false }; }
  return { title: t("members.growth.no_goal"), body: t("members.growth.no_goal_body"), fromPush: false, empty: true };
}

/** 마크다운(시안 copy-md): # 이름 — 목표, 칸마다 ## 칸 이름 + '- 내용 (M/D)'. */
export function growthMarkdown(name: string, title: string, items: GrowthItem[], kindLabel: (k: GrowthKind) => string): string {
  const head = `# ${name} — ${title}\n\n`;
  return head + GROWTH_KINDS.map((k) => `## ${kindLabel(k)}\n` + items.filter((x) => x.kind === k).map((x) => `- ${x.text} (${slashDay(x.on)})`).join("\n")).join("\n\n");
}

export function MemberGrowth({ memberId, memberName }: { memberId: string; memberName: string }) {
  const t = useT();
  const growth = useQuery({ queryKey: growthKeys.member(memberId), queryFn: () => getGrowth(memberId) });
  if (growth.isPending) { return <div aria-busy="true" aria-label={t("members.tab.growth")}><ListSkeleton rows={4} /></div>; }
  if (growth.isError) { return <LoadError error={growth.error} onRetry={() => void growth.refetch()} retrying={growth.isFetching} />; }
  return (
    <div className="flex flex-wrap items-start gap-6">
      <div className="min-w-[55%] flex-[999_1_0]">
        <GoalPanel memberId={memberId} memberName={memberName} growth={growth.data} />
      </div>
      <div className="flex-[1_1_300px]">
        <AddNote memberId={memberId} />
      </div>
    </div>
  );
}

function GoalPanel({ memberId, memberName, growth }: { memberId: string; memberName: string; growth: Growth }) {
  const t = useT();
  const toast = useToast();
  const head = useHeadline(growth);
  const [editing, setEditing] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(growthMarkdown(memberName, head.title, growth.items, (k) => t(KIND_LABEL[k])));
      toast.show(t("members.growth.copied"));
    } catch {
      toast.show(t("members.growth.copy_failed"), { tone: "danger" });
    }
  };
  return (
    <Section variant="card" title={head.title} description={t("members.growth.this_quarter")}
      action={<Button variant="secondary" size="sm" onClick={() => void copy()}>{t("members.growth.copy_md")}</Button>}>
      <div className="flex flex-col gap-4">
        {editing ? (
          <GoalForm memberId={memberId} initial={head} onDone={() => setEditing(false)} />
        ) : (
          <div className="flex flex-wrap items-start gap-x-3 gap-y-1">
            <div className="min-w-0 flex-1 text-sm text-fg-secondary">
              {head.body ? <p className="break-words">{head.body}</p> : null}
              {head.fromPush ? <p className="text-xs text-fg-muted">{t("members.growth.from_push")}</p> : null}
            </div>
            <Button variant="ghost" size="sm" onClick={() => setEditing(true)}>
              {growth.goal ? t("members.growth.edit_goal") : t("members.growth.set_goal")}
            </Button>
          </div>
        )}
        <div className="flex flex-wrap gap-4 border-t border-line pt-4">
          {GROWTH_KINDS.map((k) => <KindColumn key={k} memberId={memberId} kind={k} items={growth.items.filter((x) => x.kind === k)} />)}
        </div>
      </div>
    </Section>
  );
}

function KindColumn({ memberId, kind, items }: { memberId: string; kind: GrowthKind; items: GrowthItem[] }) {
  const t = useT();
  const label = t(KIND_LABEL[kind]);
  return (
    <section aria-label={label} className="min-w-0 flex-[1_1_12rem]">
      <h3 className="mb-2 text-sm font-medium text-fg">{label}</h3>
      {items.length === 0 ? <p className="text-sm text-fg-muted">—</p> : (
        <ul className="flex flex-col gap-2">
          {items.map((it) => <ItemRow key={`${it.origin}-${it.id}`} memberId={memberId} item={it} />)}
        </ul>
      )}
    </section>
  );
}

function ItemRow({ memberId, item }: { memberId: string; item: GrowthItem }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const remove = useMutation({
    mutationFn: () => deleteGrowthNote(memberId, item.id),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: growthKeys.member(memberId) }),
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  return (
    <li className="flex items-start gap-2 text-sm text-fg">
      <span className="shrink-0"><SourceMark kind={item.source} /></span>
      <span className="min-w-0 flex-1 break-words">
        {item.text} <small className="text-xs tabular-nums text-fg-muted">{slashDay(item.on)}</small>
      </span>
      {item.origin === "note" ? (
        <Button variant="ghost" size="sm" disabled={remove.isPending} aria-label={t("members.growth.remove_note", { text: item.text })}
          onClick={() => remove.mutate()}>{t("members.growth.remove")}</Button>
      ) : null}
    </li>
  );
}

function GoalForm({ memberId, initial, onDone }: { memberId: string; initial: Headline; onDone: () => void }) {
  const t = useT();
  const queryClient = useQueryClient();
  const [title, setTitle] = useState(initial.empty ? "" : initial.title);
  const [body, setBody] = useState(initial.empty ? "" : initial.body);
  const [missing, setMissing] = useState(false);
  const save = useMutation({
    mutationFn: () => setGrowthGoal(memberId, { title: title.trim(), body: body.trim() }),
    onSuccess: (g) => { queryClient.setQueryData(growthKeys.member(memberId), g); onDone(); },
  });
  return (
    <form aria-label={t("members.growth.goal_form")} className="flex flex-col gap-3"
      onSubmit={(e) => { e.preventDefault(); if (!title.trim()) { setMissing(true); return; } save.mutate(); }}>
      <TextField label={t("members.growth.goal_title")} value={title} onValueChange={({ value }) => setTitle(value)}
        invalid={missing} errorMessage={missing ? t("members.growth.goal_required") : undefined} inputProps={{ maxLength: 80 }} />
      <TextField label={t("members.growth.goal_body")} multiline value={body} onValueChange={({ value }) => setBody(value)} textareaProps={{ maxLength: 300, rows: 2 }} />
      <div className="flex gap-2">
        <Button type="submit" variant="primary" size="sm" loading={save.isPending}>{t("members.growth.save")}</Button>
        <Button type="button" variant="secondary" size="sm" onClick={onDone}>{t("members.growth.cancel")}</Button>
      </div>
      <SaveError error={save.error} />
    </form>
  );
}

function AddNote({ memberId }: { memberId: string }) {
  const t = useT();
  const queryClient = useQueryClient();
  const [text, setText] = useState("");
  const [kind, setKind] = useState<GrowthKind>("did");
  const [missing, setMissing] = useState(false);
  const add = useMutation({
    mutationFn: () => addGrowthNote(memberId, { kind, text: text.trim() }),
    onSuccess: (g) => { setText(""); setMissing(false); queryClient.setQueryData(growthKeys.member(memberId), g); },
  });
  return (
    <Section variant="card" title={t("members.growth.add_title")}>
      <form aria-label={t("members.growth.add_title")} className="flex flex-col gap-3"
        onSubmit={(e) => { e.preventDefault(); if (!text.trim()) { setMissing(true); return; } add.mutate(); }}>
        <TextField label={t("members.growth.note")} placeholder={t("members.growth.note")} value={text} onValueChange={({ value }) => setText(value)}
          invalid={missing} errorMessage={missing ? t("members.growth.note_required") : undefined} inputProps={{ maxLength: 200 }} />
        <Select label={t("members.growth.kind")} value={kind} onValueChange={(v) => setKind(v as GrowthKind)}
          options={ADD_ORDER.map((k) => ({ value: k, label: t(KIND_LABEL[k]) }))} />
        <Button type="submit" variant="secondary" loading={add.isPending}>{t("members.growth.add")}</Button>
        <SaveError error={add.error} />
      </form>
    </Section>
  );
}
