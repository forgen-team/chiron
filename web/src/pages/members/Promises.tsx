import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type ComponentProps } from "react";
import { Badge, Button, EmptyState, ListSkeleton, Section, Select, TextField, useToast } from "@forgen-team/ui";
import {
  addPromise, carryPromise, listMemberPromises, listPromiseRepos, promiseKeys, updatePromise,
  type PromiseOwner, type PromisePatch, type PromiseState, type TeamPromise,
} from "@/src/shared/api/promises";
import { errorMessage } from "@/src/shared/api/client";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { storedDay } from "@/src/shared/lib/format";
import { inlineLink } from "@/src/shared/ui/links";
import { LoadError } from "@/src/shared/ui/LoadState";
import { DayField } from "@/src/shared/ui/DayField";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";

/**
 * 약속(v5 ⑥) — 약속 구역(/promises)과 팀원 약속 탭(?tab=promises)이 같은 무리 목록을 쓴다.
 * 무리: 완료 후보 · 확인 필요 → 기한 지남 → 진행 중 → 끝남(시안 promTable). 확정·아직·완료·다음 1:1 로는 제자리에서.
 * PromiseAddForm 은 1:1 진행 단계(⑤)가 meetingId 를 넘겨 그대로 쓴다.
 */

const GROUPS: readonly { state: PromiseState; label: MessageKey }[] = [
  { state: "candidate", label: "members.promise.group.candidate" },
  { state: "late", label: "members.promise.group.late" },
  { state: "open", label: "members.promise.group.open" },
  { state: "done", label: "members.promise.group.done" },
];

export const STATE_TONE: Record<PromiseState, ComponentProps<typeof Badge>["tone"]> = { candidate: "informative", late: "warning", open: "neutral", done: "positive" };

const LINK_STATES = ["todo", "wip", "review", "done", "open", "merged", "closed"] as const;

/** 이 브라우저의 오늘(YYYY-MM-DD) + n일. */
export function localDayPlus(n: number, now = new Date()): string {
  const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() + n);
  const pad = (v: number) => String(v).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function daysLate(dueOn: string, now = new Date()): number {
  const [y, m, d] = dueOn.split("-").map(Number);
  const due = Date.UTC(y, m - 1, d);
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
  return Math.max(1, Math.round((today - due) / 86_400_000));
}

export function useStateText() {
  const t = useT();
  return (p: TeamPromise): string => {
    if (p.state === "done") { return t("members.promise.state.done"); }
    if (p.state === "candidate") { return t("members.promise.state.candidate"); }
    if (p.state === "late" && p.dueOn) { return t("members.promise.state.late", { count: daysLate(p.dueOn) }); }
    return p.dueOn ? t("members.promise.state.due", { date: storedDay(p.dueOn) }) : t("members.promise.state.no_due");
  };
}

const HOST_PREFIX: Record<string, { name: string; mark: string }> = { "gl:": { name: "GitLab", mark: "!" }, "bb:": { name: "Bitbucket", mark: "#" } };

/** PR/MR 키를 나눈다: 'gl:grp/sub/api#5' → GitLab · 'grp/sub/api' · '!5'. GitHub 은 접두어 없음(예전 키 그대로). */
export function prKeyParts(key: string): { host: string; repo: string; number: string } {
  const prefix = key.slice(0, 3);
  const host = HOST_PREFIX[prefix];
  const rest = host ? key.slice(3) : key;
  const hash = rest.lastIndexOf("#");
  const repo = hash > 0 ? rest.slice(0, hash) : "";
  const n = hash >= 0 ? rest.slice(hash + 1) : rest;
  return { host: host?.name ?? "GitHub", repo, number: `${host?.mark ?? "#"}${n}` };
}

/** 'owner/repo#N' → 'repo#N', 'gl:grp/sub/api#5' → 'api!5'(좁은 칸용). 저장소 없는 '#N'·Jira 키는 그대로. */
export function shortLinkKey(key: string): string {
  if (!key.includes("#")) { return key; }
  const { repo, number } = prKeyParts(key);
  return `${repo.slice(repo.lastIndexOf("/") + 1)}${number}`;
}

/** 저장소 고르기 칸의 이름: 'gl:grp/api' → 'GitLab · grp/api', GitHub 저장소는 그대로. */
export function repoLabel(repo: string): string {
  const host = HOST_PREFIX[repo.slice(0, 3)];
  return host ? `${host.name} · ${repo.slice(3)}` : repo;
}

/** 붙인 키와 그 상태. full: 저장소를 owner 까지(마우스를 올린 title 용), 아니면 'repo#N'. */
export function useLinkText() {
  const t = useT();
  const word = (s: string | null) => (s && (LINK_STATES as readonly string[]).includes(s) ? t(`members.promise.link_state.${s}` as MessageKey) : s);
  return (p: TeamPromise, full = false): string => {
    if (!p.link) { return t("members.promise.no_link"); }
    const parts = p.link.source === "g" ? prKeyParts(p.link.key) : null;
    const source = parts ? parts.host : "Jira";
    const key = full ? (parts ? `${parts.repo}${parts.number}` : p.link.key) : shortLinkKey(p.link.key);
    if (!p.link.state) { return `${source} ${key} · ${t("members.promise.link_unseen")}`; }
    const moved = p.link.prevState && p.link.prevState !== p.link.state ? `${word(p.link.prevState)} → ` : "";
    return `${source} ${key} · ${moved}${word(p.link.state)}`;
  };
}

/** 확정·아직·완료·다음 1:1 로 — 바꾼 뒤 약속 목록(구역·탭)을 모두 다시 읽는다. */
function usePromiseActions() {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: promiseKeys.all });
  const patch = useMutation({
    mutationFn: ({ id, body }: { id: string; body: PromisePatch; toast: MessageKey }) => updatePromise(id, body),
    onSuccess: async (_p, v) => { await refresh(); toast.show(t(v.toast)); },
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  const carry = useMutation({
    mutationFn: carryPromise,
    onSuccess: async () => { await refresh(); toast.show(t("members.promise.toast_carried")); },
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  const busy = patch.isPending || carry.isPending;
  return {
    busy,
    confirm: (id: string) => patch.mutate({ id, body: { status: "done" }, toast: "members.promise.toast_done" }),
    markDone: (id: string) => patch.mutate({ id, body: { status: "done" }, toast: "members.promise.toast_marked_done" }),
    notYet: (p: TeamPromise) => patch.mutate({ id: p.id, body: { status: p.link?.state ? "doing" : "todo" }, toast: "members.promise.toast_kept" }),
    carry: (id: string) => carry.mutate(id),
  };
}

/** 무리별 약속 목록. showWho: 구역에서는 사람 이름(그 팀원 약속 탭으로)을 앞에 둔다. */
export function PromiseGroups({ promises, showWho }: { promises: TeamPromise[]; showWho: boolean }) {
  const t = useT();
  const actions = usePromiseActions();
  return (
    <div className="flex flex-col gap-6">
      {GROUPS.map((g) => {
        const rows = promises.filter((p) => p.state === g.state);
        if (rows.length === 0) { return null; }
        return (
          <section key={g.state} aria-label={t(g.label)}>
            <h3 className="mb-1 text-sm font-medium text-fg-secondary">{t(g.label)} <span className="tabular-nums text-fg-tertiary">{rows.length}</span></h3>
            <ul className="divide-y divide-line">
              {rows.map((p) => <PromiseRow key={p.id} promise={p} showWho={showWho} actions={actions} />)}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

function PromiseRow({ promise: p, showWho, actions }: { promise: TeamPromise; showWho: boolean; actions: ReturnType<typeof usePromiseActions> }) {
  const t = useT();
  const stateText = useStateText();
  const linkText = useLinkText();
  const who = p.owner === "lead" ? t("members.promise.yours") : p.memberName;
  const when = p.meetingId ? t("members.promise.from_meeting", { date: storedDay(p.createdAt) }) : t("members.promise.written", { date: storedDay(p.createdAt) });
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
      <div className="min-w-0 flex-1 basis-64">
        <p className="break-words text-sm text-fg">{p.text}</p>
        <p className="text-xs text-fg-secondary">
          {showWho ? <><RouterLink className={inlineLink} href={`/members/${encodeURIComponent(p.memberId)}?tab=promises`}>{p.memberName}</RouterLink>{p.owner === "lead" ? ` · ${who}` : null}</> : who}
          {` · ${when}`}
        </p>
      </div>
      {/* 연결 · 상태 · 동작은 고정 폭 칸 — 줄마다 배지·버튼 길이가 달라도 열이 맞는다(좁으면 통째로 다음 줄로). */}
      <div className="ml-auto flex shrink-0 flex-wrap items-center gap-x-4 gap-y-2">
        <span className="w-48 truncate text-xs text-fg-secondary" title={linkText(p, true)}>{linkText(p)}</span>
        <span className="w-36"><Badge tone={STATE_TONE[p.state]}>{stateText(p)}</Badge></span>
        <div role="group" aria-label={t("members.promise.actions", { text: p.text })} className="flex w-56 justify-end gap-2">
          {p.state === "done" ? null : p.state === "candidate" ? (
            <>
              <Button size="sm" variant="primary" disabled={actions.busy} onClick={() => actions.confirm(p.id)}>{t("members.promise.confirm")}</Button>
              <Button size="sm" variant="secondary" disabled={actions.busy} onClick={() => actions.notYet(p)}>{t("members.promise.not_yet")}</Button>
            </>
          ) : (
            <>
              <Button size="sm" variant="secondary" disabled={actions.busy} onClick={() => actions.markDone(p.id)}>{t("members.promise.mark_done")}</Button>
              <Button size="sm" variant="secondary" disabled={actions.busy || p.carriedAt !== null} onClick={() => actions.carry(p.id)}>
                {p.carriedAt ? t("members.promise.carried") : t("members.promise.carry")}
              </Button>
            </>
          )}
        </div>
      </div>
    </li>
  );
}

/**
 * 새 약속 한 줄: 내용 · 누구 몫(팀원 이름 / 나) · 기한(처음 값 7일 뒤) · 이슈·PR(DES-88 · #2231 · owner/repo#2231 · PR 주소).
 * '#2231' 은 그 팀원의 저장소가 하나면 서버가 채우고, 여럿이면 여기서 저장소 칸이 나타나 고르게 한다.
 * 1:1 진행 단계(⑤)는 meetingId 와 다음 1:1 날(defaultDue)을 넘긴다.
 */
export function PromiseAddForm({ memberId, memberName, meetingId, defaultDue }: { memberId: string; memberName: string; meetingId?: string; defaultDue?: string }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const [text, setText] = useState("");
  const [owner, setOwner] = useState<PromiseOwner>("member");
  const [due, setDue] = useState(defaultDue ?? localDayPlus(7));
  const [link, setLink] = useState("");
  const [repo, setRepo] = useState("");
  const [missing, setMissing] = useState(false);
  const [repoMissing, setRepoMissing] = useState(false);
  const repos = useQuery({ queryKey: promiseKeys.repos(memberId), queryFn: () => listPromiseRepos(memberId) });
  const bareNumber = /^[#!]?[0-9]{1,7}$/.exec(link.trim());
  const pickRepo = bareNumber !== null && (repos.data?.length ?? 0) > 1;
  const linkKey = () => {
    const v = link.trim();
    if (!pickRepo) { return v; }
    return `${repo}#${v.replace(/^[#!]/, "")}`;
  };
  const add = useMutation({
    mutationFn: () => addPromise(memberId, { owner, text: text.trim(), dueOn: due, linkKey: linkKey(), meetingId }),
    onSuccess: async () => {
      setText(""); setLink(""); setMissing(false); setRepoMissing(false);
      await queryClient.invalidateQueries({ queryKey: promiseKeys.all });
      toast.show(t("members.promise.added"));
    },
  });
  const submit = () => {
    const noText = !text.trim();
    const noRepo = pickRepo && !repo;
    setMissing(noText); setRepoMissing(noRepo);
    if (noText || noRepo) { return; }
    add.mutate();
  };
  return (
    <form aria-label={t("members.promise.add_title")} className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); submit(); }}>
      <h3 className="text-sm font-medium text-fg-secondary">{t("members.promise.add_title")}</h3>
      {/* 두 줄로 고정 — 1줄: 무엇을(내용 · 이슈·PR), 2줄: 누구 몫 · 기한 · 추가. 1:1 진행 왼쪽 칸(Witems 1280 에서 약 380px)과
          약속 탭(약 740px)에서 같은 모양: 내용·누구 몫만 늘고 줄며, 두 줄 다 약 360px 까지 접히지 않는다.
          칸 폭은 감싸는 div 가 정한다(킷 칸의 className 은 안쪽 입력 상자에 붙는다). 날짜 칸 아래 '날짜 지우기' 가 있어 위쪽을 맞추고,
          버튼은 라벨 높이만큼 내려 입력 상자(40px) 가운데에 둔다. */}
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-40 flex-1">
          <TextField label={t("members.promise.text")} placeholder={t("members.promise.text_placeholder")}
            value={text} onValueChange={({ value }) => setText(value)} invalid={missing} errorMessage={missing ? t("members.promise.text_required") : undefined} inputProps={{ maxLength: 200 }} />
        </div>
        <div className="w-36">
          <TextField label={t("members.promise.link")} placeholder={t("members.promise.link_placeholder")}
            value={link} onValueChange={({ value }) => setLink(value)} inputProps={{ maxLength: 200 }} />
        </div>
      </div>
      {/* PR 번호만 적었고 이 팀원의 저장소가 여럿일 때만 — 같은 번호가 저장소마다 다른 PR 이다. */}
      {pickRepo ? (
        <div className="max-w-80">
          <Select label={t("members.promise.repo")} placeholder={t("members.promise.repo_placeholder")} value={repo}
            onValueChange={(v) => { setRepo(v); setRepoMissing(false); }} options={(repos.data ?? []).map((r) => ({ value: r, label: repoLabel(r) }))}
            invalid={repoMissing} errorMessage={repoMissing ? t("members.promise.repo_required") : undefined} />
        </div>
      ) : null}
      <div className="flex flex-wrap items-start gap-3">
        {/* 좁으면 긴 이름이 잘린다 — 마우스를 올리면 전체 이름. */}
        <div className="min-w-24 max-w-36 flex-1" title={owner === "member" ? memberName : t("members.promise.owner_me")}>
          <Select label={t("members.promise.owner")} value={owner} onValueChange={(v) => setOwner(v as PromiseOwner)}
            options={[{ value: "member", label: memberName }, { value: "lead", label: t("members.promise.owner_me") }]} />
        </div>
        <DayField label={t("members.promise.due")} value={due} onChange={setDue} clearable />
        <div className="mt-7 flex h-10 items-center">
          <Button type="submit" variant="secondary" loading={add.isPending}>{t("members.promise.add")}</Button>
        </div>
      </div>
      <SaveError error={add.error} />
    </form>
  );
}

/** 팀원 약속 탭: 이 사람의 약속(무리별) + 새 약속. */
export function MemberPromises({ memberId, memberName }: { memberId: string; memberName: string }) {
  const t = useT();
  const promises = useQuery({ queryKey: promiseKeys.member(memberId), queryFn: () => listMemberPromises(memberId) });
  return (
    <Section title={t("members.tab.promises")} description={t("members.promise.hint")}>
      <div className="flex flex-col gap-8">
        {promises.isPending ? <ListSkeleton rows={3} /> : promises.isError ? <LoadError error={promises.error} onRetry={() => void promises.refetch()} /> : (
          promises.data.length === 0
            ? <EmptyState title={t("members.promise.empty")} description={t("members.promise.empty_hint")} />
            : <PromiseGroups promises={promises.data} showWho={false} />
        )}
        <PromiseAddForm memberId={memberId} memberName={memberName} />
      </div>
    </Section>
  );
}
