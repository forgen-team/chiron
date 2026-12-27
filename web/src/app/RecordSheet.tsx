import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { Link, useLocation, useNavigate, useNavigationType } from "react-router-dom";
import { listMembers, teamKeys, type Member } from "@/src/shared/api/team";
import { useT } from "@/src/shared/i18n";
import { Button, EmptyState, List, ListRow, ListSkeleton, Sheet, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RECORD_KINDS, RecordForm, type RecordKind } from "./RecordForms";

/** 시트가 쓰는 주소 키 — 닫을 때 모두 지운다(같은 폼은 키 하나). */
const KEYS = ["record", "member", "axis"] as const;

const MEMBER_PATH = /^\/members\/([^/]+)/;

interface RecordRoute {
  /** ?record= 값. 없으면 시트가 닫혀 있다. */
  record: string | null;
  /** 지금 경로의 팀원(/members/:id…) 또는 ?member=. */
  memberId: string | null;
  /** 성향 미리 고르기(?axis=). */
  axis: string;
  setKeys: (changes: Partial<Record<(typeof KEYS)[number], string | null>>) => void;
  /** 닫기: 이 시트를 push 로 연 것이면 뒤로, 아니면 replace 로 키만 지운다(시안 closeQ). */
  close: () => void;
  /** 면담 만든 뒤 새 주소로 — 시트 키는 새 주소에 없다(replace). */
  replaceWith: (to: string) => void;
}

function useRecordRoute(): RecordRoute {
  const { pathname, search } = useLocation();
  const navType = useNavigationType();
  const navigate = useNavigate();
  const params = new URLSearchParams(search);
  const record = params.get("record");
  const open = record !== null;
  const pathMember = MEMBER_PATH.exec(pathname)?.[1];
  const memberId = pathMember ? decodeURIComponent(pathMember) : params.get("member");

  // 바로 앞 기록이 같은 경로에서 시트를 연 push 였는지 — 시트 안의 replace(팀원·종류 고르기)에도 유지된다.
  const pushed = useRef(false);
  // 열린 한 번에 닫기는 한 번만 — 부품이 onOpenChange(false) 를 겹쳐 불러도 두 번 뒤로 가지 않게.
  const closing = useRef(false);
  const wasOpen = useRef(false);
  const previous = useRef<{ pathname: string; search: string } | null>(null);
  useEffect(() => {
    if (open && !wasOpen.current) {
      closing.current = false;
      const prev = previous.current;
      pushed.current = navType === "PUSH" && prev !== null && prev.pathname === pathname
        && KEYS.every((k) => !new URLSearchParams(prev.search).has(k));
    }
    if (!open) { pushed.current = false; }
    wasOpen.current = open;
    previous.current = { pathname, search };
  }, [open, navType, pathname, search]);

  const setKeys: RecordRoute["setKeys"] = (changes) => {
    const next = new URLSearchParams(search);
    for (const [key, value] of Object.entries(changes)) {
      if (value === null || value === undefined) { next.delete(key); } else { next.set(key, value); }
    }
    const q = next.toString();
    navigate({ pathname, search: q ? `?${q}` : "" }, { replace: true });
  };
  const close = () => {
    if (closing.current) { return; }
    closing.current = true;
    if (pushed.current) { pushed.current = false; navigate(-1); return; }
    setKeys({ record: null, member: null, axis: null });
  };
  return { record, memberId, axis: params.get("axis") ?? "", setKeys, close, replaceWith: (to) => navigate(to, { replace: true }) };
}

/**
 * 기록 시트: 어느 화면이든 주소에 ?record= 를 얹으면 열린다.
 * ?record=1 종류 고르기 · meeting|evidence|judgment|state|action 그 폼. 팀원은 경로(/members/:id…)나 ?member= 로 정하고, 없으면 먼저 고른다.
 */
export function RecordSheet() {
  const route = useRecordRoute();
  return route.record === null ? null : <RecordSheetBody route={route} record={route.record} />;
}

function RecordSheetBody({ route, record }: { route: RecordRoute; record: string }) {
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const member = route.memberId ? members.data?.find((m) => m.id === route.memberId) : undefined;
  const kind = RECORD_KINDS.find((k) => k.key === record);
  const formId = useId();
  const [busy, setBusy] = useState(false);
  const toast = useToast();
  const onBusyChange = useCallback((b: boolean) => setBusy(b), []);
  const t = useT();

  let title = t("app.record.title");
  let content: JSX.Element;
  if (members.isPending) {
    content = <div aria-busy="true" aria-label={t("app.record.member_list")}><ListSkeleton rows={3} /></div>;
  } else if (members.isError) {
    content = <LoadError compact what={t("app.record.member_list")} error={members.error} onRetry={() => void members.refetch()} retrying={members.isFetching} />;
  } else if (!member) {
    title = t("app.record.title_who");
    content = <MemberPick members={(members.data ?? []).filter((m) => !m.archivedAt)} onPick={(id) => route.setKeys({ member: id })} />;
  } else if (!kind) {
    title = t("app.record.title_member", { name: member.displayName });
    content = <KindPick onPick={(key) => route.setKeys({ record: key })} />;
  } else {
    title = `${member.displayName} · ${t(kind.label)}`;
    content = (
      <div className="flex flex-col gap-4">
        <RecordForm kind={kind.key} memberId={member.id} axis={route.axis} formId={formId} onBusyChange={onBusyChange}
          onDone={(message) => { toast.show(message); route.close(); }}
          onMeeting={(meetingId) => route.replaceWith(`/members/${encodeURIComponent(member.id)}/meetings/${encodeURIComponent(meetingId)}?step=run`)}
          onCancel={route.close} />
        <Button variant="ghost" size="sm" className="self-start" onClick={() => route.setKeys({ record: "1" })}>{t("app.record.other_kind")}</Button>
      </div>
    );
  }
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { route.close(); } }} title={title} desktop="dialog"
      footer={member && kind ? <SheetFooter label={t(kind.submit)} formId={formId} busy={busy} onCancel={route.close} /> : undefined}>
      {content}
    </Sheet>
  );
}

function SheetFooter({ label, formId, busy, onCancel }: { label: string; formId: string; busy: boolean; onCancel: () => void }) {
  const t = useT();
  return (
    <>
      <Button variant="secondary" onClick={onCancel}>{t("common.cancel")}</Button>
      <Button type="submit" form={formId} variant="primary" loading={busy}>{label}</Button>
    </>
  );
}

function MemberPick({ members, onPick }: { members: Member[]; onPick: (id: string) => void }) {
  const t = useT();
  if (members.length === 0) {
    return (
      <EmptyState title={t("app.record.no_members")}
        action={<Button asChild variant="secondary"><Link to="/members?new=1">{t("app.action.member_add")}</Link></Button>} />
    );
  }
  return (
    <List aria-label={t("app.nav.members")}>
      {members.map((m) => <ListRow key={m.id} title={m.displayName} meta={m.role ?? undefined} trailing={<ChevronRight aria-hidden="true" className="size-4 text-fg-muted" />} onClick={() => onPick(m.id)} />)}
    </List>
  );
}

function KindPick({ onPick }: { onPick: (kind: RecordKind) => void }) {
  const t = useT();
  return (
    <List aria-label={t("app.record.kinds")}>
      {RECORD_KINDS.map((k) => <ListRow key={k.key} title={t(k.label)} trailing={<ChevronRight aria-hidden="true" className="size-4 text-fg-muted" />} onClick={() => onPick(k.key)} />)}
    </List>
  );
}
