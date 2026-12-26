import { useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { errorMessage, getStatus } from "@/src/shared/api/client";
import {
  draftPortrait, editOf, getPortrait, portraitKeys, savePortrait,
  type DraftFallback, type Portrait, type PortraitEdit, type PortraitEditItem, type PortraitItem,
} from "@/src/shared/api/portrait";
import { getSlackStatus, isSlackUserId, slackKeys } from "@/src/shared/api/slack";
import { getMember, teamKeys, type AxisCard } from "@/src/shared/api/team";
import { Button, InlineMessage, Section, Select, Skeleton, TextField, useToast } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { WhyLine } from "@/src/shared/ui/WhyLine";
import { shortDate } from "./labels";
import { useScreenParams } from "./screen";
import { CHOICE_KEYS, CHOICE_LABEL, chipInBody, inBody, pushInBody } from "./watch";

/**
 * 이 사람을 대하는 법(v5 사람 탭 맨 위): 잘 맞는 것 | 피할 것, 피드백 주는 법(공개|1:1 · 직설|질문형 · 글|말 + 메모) | 밀어줄 방향.
 * 항목마다 '왜: <행동> N번 (날짜)' 한 줄(누르면 그 판단의 원문) — 근거가 1~2개뿐인 판단은 본문에서 빼고
 * 알기 탭 맨 아래 '더 지켜볼 것'에 접는다. [다시 만들기] = 승인한 근거로 초안(AI, 안 되면 가설로), 내가 고친 것은 그대로.
 * [고치기] = 같은 자리에서 모두 고치기(라벨·행동 문장 포함) — 고친 부분은 '고침'.
 */
export function PortraitSection({ memberId, axes }: { memberId: string; axes: AxisCard[] }) {
  const t = useT();
  // 근거가 바뀌면 서버가 뒤에서 다시 만든다(자동 반영) — 그동안은 3초마다 다시 읽는다.
  const q = useQuery({ queryKey: portraitKeys.one(memberId), queryFn: () => getPortrait(memberId),
    refetchInterval: (query) => (query.state.data?.redrafting ? 3000 : false) });
  const [editing, setEditing] = useState(false);
  const draft = useDraft(memberId);
  // 예시 팀은 AI 를 쓰지 않는다 — 심어 둔 초안은 '예시 초안'(Y6 ④).
  const demo = useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000 }).data?.demo === true;
  if (q.isPending) { return <Section title={t("members.portrait.title")} variant="card"><Skeleton lines={4} /></Section>; }
  if (q.isError) { return <Section title={t("members.portrait.title")} variant="card"><SaveError error={q.error} /></Section>; }
  const p = q.data;
  const empty = !p.draftedAt && p.works.length + p.avoid.length + p.labels.length === 0 && !p.line.text && !p.feedback.origin && !p.push.origin;
  const action = editing ? null : (
    <span className="flex gap-1">
      {empty ? null : <Button variant="ghost" size="sm" onClick={() => setEditing(true)}>{t("members.portrait.edit")}</Button>}
      {p.usableEvidence > 0 && !empty ? <Button variant="ghost" size="sm" loading={draft.isPending} onClick={() => draft.mutate()}>{t("members.portrait.redraft")}</Button> : null}
    </span>
  );
  const lead = p.draftedAt ? `${t("members.portrait.hint")} · ${t("members.portrait.drafted_on", { date: shortDate(p.draftedAt) })}` : t("members.portrait.hint");
  // AI·규칙이 만든 부분이 하나라도 있으면 'AI 초안 · 근거 N개'(팀장이 고친 부분은 항목마다 '고침').
  const description = !empty && hasDraftPart(p)
    ? `${t(demo ? "members.portrait.example_badge" : "members.portrait.ai_badge", { count: p.usableEvidence })}${p.draftedAt ? ` · ${t("members.portrait.drafted_on", { date: shortDate(p.draftedAt) })}` : ""}`
    : lead;
  return (
    <Section title={t("members.portrait.title")} description={description}
      action={action} variant="card" aria-label={t("members.portrait.title")}>
      <div className="flex flex-col gap-3">
        {p.redrafting && !editing ? <InlineMessage>{t("members.portrait.redrafting")}</InlineMessage> : null}
        <DraftNotice result={draft.data} error={draft.error} />
        {editing ? <PortraitForm memberId={memberId} portrait={p} axes={axes} onDone={() => setEditing(false)} />
          : empty ? (p.redrafting ? null : <EmptyPortrait memberId={memberId} usable={p.usableEvidence} busy={draft.isPending} onDraft={() => draft.mutate()} />)
            : <PortraitView portrait={p} />}
      </div>
    </Section>
  );
}

/** 팀장이 쓰지 않은(AI·규칙 초안) 부분이 있는지. */
function hasDraftPart(p: Portrait): boolean {
  const origins = [p.line.origin, p.feedback.origin, p.push.origin, ...p.labels.map((x) => x.origin), ...p.works.map((x) => x.origin), ...p.avoid.map((x) => x.origin)];
  return origins.some((o) => o === "ai");
}

function useDraft(memberId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => draftPortrait(memberId, true),
    onSuccess: async (res) => {
      queryClient.setQueryData(portraitKeys.one(memberId), res.portrait);
      await queryClient.invalidateQueries({ queryKey: portraitKeys.all, exact: true });
    },
  });
}

const FALLBACK_TEXT: Record<Exclude<DraftFallback, "">, MessageKey> = {
  ai_unavailable: "members.portrait.fallback.ai_unavailable",
  ai_failed: "members.portrait.fallback.ai_failed",
  held: "members.portrait.fallback.held",
  blocked: "members.portrait.fallback.blocked",
  unusable_reply: "members.portrait.fallback.unusable",
  no_valid_items: "members.portrait.fallback.unusable",
};

function DraftNotice({ result, error }: { result: { fallback: DraftFallback; dropped: number } | undefined; error: unknown }) {
  const t = useT();
  if (error) { return <SaveError error={error} />; }
  if (!result) { return null; }
  const lines = [result.fallback ? t(FALLBACK_TEXT[result.fallback]) : null, result.dropped > 0 ? t("members.portrait.dropped", { count: result.dropped }) : null].filter(Boolean);
  if (lines.length === 0) { return null; }
  return <InlineMessage tone={result.fallback === "held" ? "warning" : "neutral"}>{lines.join(" ")}</InlineMessage>;
}

function EmptyPortrait({ memberId, usable, busy, onDraft }: { memberId: string; usable: number; busy: boolean; onDraft: () => void }) {
  const t = useT();
  if (usable === 0) {
    return (
      <div className="flex flex-col items-start gap-3">
        <p className="text-sm text-fg-secondary">{t("members.portrait.no_evidence")}</p>
        <NoEvidenceNext memberId={memberId} />
      </div>
    );
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="min-w-0">
        <p className="text-sm font-semibold text-fg">{t("members.portrait.empty")}</p>
        <p className="text-sm text-fg-secondary">{t("members.portrait.empty_hint")}</p>
      </div>
      <Button variant="secondary" size="sm" loading={busy} onClick={onDraft}>{t("members.portrait.draft")}</Button>
    </div>
  );
}

/**
 * 근거가 없을 때 다음 행동 하나(감사 r6 X7①): 슬랙이 꺼져 있으면 [슬랙 연결](연결 › 슬랙 가져오기),
 * 켜져 있는데 이 팀원에 슬랙 사용자 ID 가 없으면 [슬랙 ID 넣기](정보 고치기, 슬랙 칸 펼침). 둘 다 됐으면 기다리면 되니 단추 없음.
 */
function NoEvidenceNext({ memberId }: { memberId: string }) {
  const t = useT();
  const { href } = useScreenParams();
  const slack = useQuery({ queryKey: slackKeys.status, queryFn: getSlackStatus });
  const member = useQuery({ queryKey: teamKeys.member(memberId), queryFn: () => getMember(memberId) });
  if (!slack.isSuccess) { return null; }
  if (!slack.data.settings.enabled) {
    return <Button asChild size="sm" variant="secondary"><RouterLink href="/settings/slack">{t("members.portrait.connect_slack")}</RouterLink></Button>;
  }
  if (!member.isSuccess || isSlackUserId(member.data.slackName)) { return null; }
  return <Button asChild size="sm" variant="secondary"><RouterLink href={href({ edit: "slack" })}>{t("members.portrait.add_slack_id")}</RouterLink></Button>;
}

/** 두 칸: 잘 맞는 것 | 피할 것, 그 아래 피드백 주는 법 | 밀어줄 방향. 좁으면 한 칸씩. 약한 판단은 빼고 그린다. */
function PortraitView({ portrait: p }: { portrait: Portrait }) {
  const t = useT();
  const none = <p className="text-sm text-fg-muted">{t("members.portrait.not_known")}</p>;
  const works = p.works.filter((x) => inBody(x));
  const avoid = p.avoid.filter((x) => inBody(x));
  const chips = CHOICE_KEYS.filter((k) => chipInBody(p, k));
  return (
    <div className="grid border-t border-line md:grid-cols-2">
      <Cell title={t("members.portrait.works")}>{works.length ? works.map((x) => <HowItem key={x.id} item={x} tone="ok" />) : none}</Cell>
      <Cell title={t("members.portrait.avoid")} right>{avoid.length ? avoid.map((x) => <HowItem key={x.id} item={x} tone="no" />) : none}</Cell>
      <Cell title={t("members.portrait.feedback")} top>
        {chips.length > 0 || p.feedback.note ? (
          <>
            <div className="flex flex-wrap gap-2">
              {CHOICE_KEYS.map((k) => {
                const [a, b] = Object.entries(CHOICE_LABEL[k]);
                const on = chips.includes(k) ? (p.feedback[k] === a[0] ? "a" : "b") : "";
                return <Pair key={k} a={t(a[1])} b={t(b[1])} on={on} />;
              })}
            </div>
            {chips.map((k) => <WhyLine key={k} basis={p.feedback.basis?.[k]} label={t(CHOICE_LABEL[k][p.feedback[k]])} />)}
            {p.feedback.note ? <p className="mt-2 text-sm text-fg-secondary">{p.feedback.note}</p> : null}
            {p.feedback.origin === "lead" ? <p className="mt-1 text-xs text-fg-muted">{t("members.portrait.edited")}</p> : null}
          </>
        ) : none}
      </Cell>
      <Cell title={t("members.portrait.push")} top right>
        {pushInBody(p) ? (
          <div className="flex flex-col gap-1">
            <p className="text-sm font-semibold text-fg">{p.push.title}</p>
            {p.push.body ? <p className="text-sm text-fg-secondary">{p.push.body}</p> : null}
            {p.push.origin === "lead" ? <p className="text-xs text-fg-muted">{t("members.portrait.edited")}</p> : null}
            <WhyLine basis={p.push.basis ?? null} label={p.push.title} />
          </div>
        ) : none}
      </Cell>
    </div>
  );
}

function Cell({ title, children, right = false, top = false }: { title: string; children: ReactNode; right?: boolean; top?: boolean }) {
  return (
    <div className={`min-w-0 py-3 md:px-4 ${right ? "md:border-l md:border-line" : "md:pl-0"} ${top ? "border-t border-line" : ""}`}>
      <h3 className="mb-2 text-xs font-semibold text-fg-muted">{title}</h3>
      <div className="flex flex-col gap-3">{children}</div>
    </div>
  );
}

/** ▌판단 / 축 · 고침 / 왜: <행동> N번 (날짜) ▸ 원문 N개. */
function HowItem({ item, tone }: { item: PortraitItem; tone: "ok" | "no" }) {
  const t = useT();
  return (
    <div className={`flex flex-col gap-1 border-l-4 pl-3 ${tone === "ok" ? "border-success" : "border-warning"}`}>
      <p className="text-sm text-fg">{item.text}</p>
      <p className="text-xs text-fg-muted">{[item.axisLabel, item.origin === "lead" ? t("members.portrait.edited") : ""].filter(Boolean).join(" · ")}</p>
      <WhyLine basis={item.basis} label={item.text} />
    </div>
  );
}

/** 둘 중 하나(공개|1:1 …). 모르면 둘 다 꺼짐. */
function Pair({ a, b, on }: { a: string; b: string; on: "a" | "b" | "" }) {
  const cls = (me: boolean) => `px-2 py-1 ${me ? "bg-fg text-fg-inverse font-semibold" : "text-fg-muted"}`;
  return (
    <span className="inline-flex border border-line text-xs">
      <span className={cls(on === "a")} aria-current={on === "a" ? "true" : undefined}>{a}</span>
      <span className={cls(on === "b")} aria-current={on === "b" ? "true" : undefined}>{b}</span>
    </span>
  );
}

// ---- 고치기 ----

type ListKey = "labels" | "works" | "avoid";

function PortraitForm({ memberId, portrait, axes, onDone }: { memberId: string; portrait: Portrait; axes: AxisCard[]; onDone: () => void }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const [e, setE] = useState<PortraitEdit>(() => editOf(portrait));
  const save = useMutation({
    mutationFn: (edit: PortraitEdit) => savePortrait(memberId, edit),
    onSuccess: async (p) => {
      queryClient.setQueryData(portraitKeys.one(memberId), p);
      await queryClient.invalidateQueries({ queryKey: portraitKeys.all, exact: true });
      toast.show(t("members.portrait.saved"));
      onDone();
    },
  });
  const axisOptions = axes.map((a) => ({ value: a.key, label: a.label }));
  const setList = (k: ListKey, list: PortraitEditItem[]) => setE((prev) => ({ ...prev, [k]: list }));
  const list = (k: ListKey, title: MessageKey, max: number) => (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-xs font-semibold text-fg-muted">{t(title)}</legend>
      {e[k].map((it, i) => (
        <div key={it.id || `new-${i}`} className="flex flex-wrap items-end gap-2">
          <Select label={<span className="sr-only">{t("members.portrait.axis")}</span>} className="w-48" options={axisOptions} value={it.axisKey}
            onValueChange={(v) => setList(k, e[k].map((x, j) => (j === i ? { ...x, axisKey: v } : x)))} />
          <div className="min-w-0 flex-1">
            <TextField label={<span className="sr-only">{t("members.portrait.text")}</span>} value={it.text}
              onValueChange={({ value }) => setList(k, e[k].map((x, j) => (j === i ? { ...x, text: value } : x)))} inputProps={{ maxLength: k === "labels" ? 30 : 200 }} />
          </div>
          <Button variant="ghost" size="sm" onClick={() => setList(k, e[k].filter((_, j) => j !== i))}>{t("members.portrait.remove")}</Button>
        </div>
      ))}
      {e[k].length < max ? (
        <div><Button variant="ghost" size="sm" onClick={() => setList(k, [...e[k], { id: "", axisKey: axes[0]?.key ?? "", text: "" }])}>{t("members.portrait.add")}</Button></div>
      ) : null}
    </fieldset>
  );
  const choice = (field: "where" | "how" | "medium", a: [string, MessageKey], b: [string, MessageKey]) => (
    <Select label={<span className="sr-only">{`${t(a[1])} / ${t(b[1])}`}</span>}
      className="w-40" value={e.feedback[field] || "-"}
      options={[{ value: "-", label: t("members.portrait.choice_unknown") }, { value: a[0], label: t(a[1]) }, { value: b[0], label: t(b[1]) }]}
      onValueChange={(v) => setE((prev) => ({ ...prev, feedback: { ...prev.feedback, [field]: v === "-" ? "" : v } }))} />
  );
  return (
    <form className="flex flex-col gap-4 border-t border-line pt-3" onSubmit={(ev) => { ev.preventDefault(); save.mutate({ ...e, labels: e.labels.filter((x) => x.text.trim()), works: e.works.filter((x) => x.text.trim()), avoid: e.avoid.filter((x) => x.text.trim()) }); }}>
      {list("labels", "members.portrait.labels", 3)}
      <TextField label={t("members.portrait.line")} value={e.line} onValueChange={({ value }) => setE((prev) => ({ ...prev, line: value }))} inputProps={{ maxLength: 200 }} />
      {list("works", "members.portrait.works", 8)}
      {list("avoid", "members.portrait.avoid", 8)}
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 text-xs font-semibold text-fg-muted">{t("members.portrait.feedback")}</legend>
        <div className="flex flex-wrap gap-2">
          {choice("where", ["public", "members.portrait.where_public"], ["private", "members.portrait.where_private"])}
          {choice("how", ["direct", "members.portrait.how_direct"], ["question", "members.portrait.how_question"])}
          {choice("medium", ["written", "members.portrait.medium_written"], ["spoken", "members.portrait.medium_spoken"])}
        </div>
        <TextField label={t("members.portrait.note")} value={e.feedback.note} onValueChange={({ value }) => setE((prev) => ({ ...prev, feedback: { ...prev.feedback, note: value } }))} inputProps={{ maxLength: 200 }} />
      </fieldset>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 text-xs font-semibold text-fg-muted">{t("members.portrait.push")}</legend>
        <TextField label={t("members.portrait.push_title")} value={e.push.title} onValueChange={({ value }) => setE((prev) => ({ ...prev, push: { ...prev.push, title: value } }))} inputProps={{ maxLength: 60 }} />
        <TextField label={t("members.portrait.push_body")} value={e.push.body} onValueChange={({ value }) => setE((prev) => ({ ...prev, push: { ...prev.push, body: value } }))} inputProps={{ maxLength: 300 }} />
      </fieldset>
      {save.isError ? <InlineMessage tone="danger">{errorMessage(save.error)}</InlineMessage> : null}
      <div className="flex gap-2">
        <Button type="submit" variant="primary" size="sm" loading={save.isPending}>{t("members.portrait.save")}</Button>
        <Button variant="ghost" size="sm" onClick={onDone}>{t("members.portrait.cancel")}</Button>
      </div>
    </form>
  );
}
