import { useEffect, useRef } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { ApiError } from "@/src/shared/api/client";
import { reviewKeys } from "@/src/shared/api/review";
import { hidePendingMembers, todayKeys, type TodayView } from "@/src/shared/api/signals";
import { deleteMember, getMember, teamKeys, type Member } from "@/src/shared/api/team";
import { t } from "@/src/shared/i18n";
import {
  addPendingDelete, clearPendingAlive, isPendingAlive, markPendingAlive, onPendingDeletesChange, pendingDeletes, removePendingDelete,
} from "@/src/shared/lib/pendingDeletes";
import { TOAST_MS, useConfirm, useToast } from "@forgen-team/ui";

/** 이 탭이 되돌리기를 기다리는 삭제(팀원 id → 지금 바로 지우기). 페이지를 떠나면(pagehide) keepalive 로 마저 지운다. */
const inFlight = new Map<string, () => void>();
let listening = false;

function commitOnPageHide() {
  if (listening || typeof window === "undefined") { return; }
  listening = true;
  window.addEventListener("pagehide", () => { for (const commit of [...inFlight.values()]) { commit(); } });
}

/** 테스트 사이 정리용: 이 탭의 진행 중 삭제를 잊는다(타이머는 각 테스트가 정리). */
export function forgetInFlightDeletes() {
  inFlight.clear();
}

/** 다른 탭·다시 연 탭이 "끝났나" 확인하기까지 기다리는 시간: 되돌리기 창 + 지우기 요청 여유. */
export const RECOVER_AFTER_MS = TOAST_MS.withAction + 10_000;

/** 토스트를 띄운 탭이 "아직 기다리는 중" 신호를 남기는 간격. 다른 탭은 이 3배 안의 신호면 살아 있다고 본다. */
export const ALIVE_EVERY_MS = 5_000;

function refreshAll(queryClient: QueryClient) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: teamKeys.members }),
    queryClient.invalidateQueries({ queryKey: todayKeys.all }),
    queryClient.invalidateQueries({ queryKey: reviewKeys.all }),
  ]);
}

type Toast = ReturnType<typeof useToast>;

/** 지우지 못했을 때: 숨김을 풀어 다시 보이게 하고 [다시 지우기]. 다시 지우기는 확인을 이미 받은 것이라 바로 지운다. */
function showFailed(toast: Toast, queryClient: QueryClient, member: { id: string; name: string }) {
  removePendingDelete(member.id);
  void refreshAll(queryClient);
  toast.show(t("members.delete.failed", { name: member.name }), {
    tone: "danger",
    action: {
      label: t("members.delete.again"),
      onAction: () => {
        void deleteMember(member.id)
          .then(() => { toast.show(t("members.delete.done", { name: member.name })); })
          .catch(() => showFailed(toast, queryClient, member))
          .finally(() => { void refreshAll(queryClient); });
      },
    },
  });
}

/**
 * 팀원 삭제: 일반 확인 한 번 → 앱 어디에서나 바로 숨기고(pendingDeletes — 같은 앱의 다른 탭도) [되돌리기] 토스트(10초)
 * → 토스트가 사라지면(되돌리기를 누른 때 말고) 실제로 지운다. 서버에는 지우기 전까지 아무 표시도 남기지 않는다(삭제는 흔적 없이 — internal/principles).
 * 지우지 못하면(오프라인 등) 다시 보이게 하고 "지우지 못했어요 [다시 지우기]".
 * 팀원 화면 ⋯·팀원 목록 행 ⋯·오늘 "함께 일하지 않게 된 팀원" ⋯ 이 같은 흐름을 쓴다. onHidden 은 숨긴 직후(목록으로 옮기기 등).
 */
export function useDeleteMember() {
  const confirm = useConfirm();
  const toast = useToast();
  const queryClient = useQueryClient();

  return async (member: Pick<Member, "id" | "displayName">, onHidden?: () => void): Promise<boolean> => {
    // 확인 창 문구 — 삭제(영구)와 함께 일하지 않게 됨(보관)의 차이를 한 줄로.
    const ok = await confirm({
      title: t("members.delete.title", { name: member.displayName }), description: t("members.delete.description"),
      confirmLabel: t("members.delete.confirm"), tone: "danger",
    });
    if (!ok) { return false; }
    const entry = { id: member.id, name: member.displayName };
    addPendingDelete({ ...entry, at: Date.now() });
    queryClient.setQueryData<Member[]>(teamKeys.members, (list) => list?.filter((m) => m.id !== member.id));
    queryClient.setQueriesData<TodayView>({ queryKey: todayKeys.all }, (v) => (v ? hidePendingMembers(v) : v));
    void queryClient.invalidateQueries({ queryKey: reviewKeys.all });
    onHidden?.();

    let settled = false;
    const alive = window.setInterval(() => markPendingAlive(member.id), ALIVE_EVERY_MS);
    markPendingAlive(member.id);
    const finish = () => { settled = true; window.clearInterval(alive); clearPendingAlive(member.id); inFlight.delete(member.id); };
    const commit = (keepalive: boolean) => {
      if (settled) { return; }
      finish();
      void deleteMember(member.id, { keepalive })
        .then(() => {
          removePendingDelete(member.id);
          queryClient.removeQueries({ queryKey: teamKeys.member(member.id) });
          queryClient.removeQueries({ queryKey: teamKeys.axes(member.id) });
          void refreshAll(queryClient);
        })
        // 페이지를 떠나는 중이면(keepalive) 결과를 볼 수 없다 — 다시 열었을 때 PendingDeleteWatcher 가 확인한다
        .catch(() => { if (!keepalive) { showFailed(toast, queryClient, entry); } });
    };
    inFlight.set(member.id, () => commit(true));
    commitOnPageHide();
    // 지우는 때는 토스트가 실제로 사라진 때(kit onClose) — 따로 10초를 세면 마우스·포커스로 토스트가 멈춘 동안
    // 먼저 지워져 [되돌리기]가 듣지 않았다. [되돌리기](action) 말고는 모두(시간 끝·닫기·밀림·앱 내려감) 지운다.
    // 탭을 닫거나 새로 고치면 onClose 가 오지 않으니 pagehide(keepalive)·PendingDeleteWatcher 가 맡는다.
    toast.undo(t("members.delete.done", { name: member.displayName }), () => {
      if (settled) { return; }
      finish();
      removePendingDelete(member.id);
      void refreshAll(queryClient);
    }, { onClose: (reason) => { if (reason !== "action") { commit(false); } } });
    return true;
  };
}

/**
 * 셸 둘(단독판·Witems)에 붙는 감시자:
 * - 숨김 목록이 바뀌면(이 탭·다른 탭) 팀원·오늘·근거 후보를 다시 읽어 같은 숨김을 보게 한다.
 * - 이 탭이 시작하지 않은 대기 삭제(다른 탭, 또는 닫혔다 다시 연 탭)는 되돌리기 창이 끝난 뒤 서버에 그 팀원이 남았는지 본다 —
 *   없으면(404) 끝난 것이라 목록에서 지우고, 남아 있으면 지우지 못한 것이라 "지우지 못했어요 [다시 지우기]".
 */
export function PendingDeleteWatcher() {
  const queryClient = useQueryClient();
  const toast = useToast();
  const timers = useRef(new Map<string, number>());

  useEffect(() => {
    const check = (id: string, name: string) => {
      timers.current.delete(id);
      if (inFlight.has(id) || !pendingDeletes().some((e) => e.id === id)) { return; }
      // 토스트를 띄운 탭이 아직 기다리는 중(토스트가 멈춤) — 숨김을 풀지 않고 나중에 다시 본다
      if (isPendingAlive(id, ALIVE_EVERY_MS * 3)) {
        timers.current.set(id, window.setTimeout(() => check(id, name), ALIVE_EVERY_MS));
        return;
      }
      void getMember(id)
        .then(() => showFailed(toast, queryClient, { id, name }))
        .catch((error: unknown) => {
          if (error instanceof ApiError && error.status === 404) { removePendingDelete(id); void refreshAll(queryClient); }
          // 그 밖의 오류(서버에 닿지 못함)는 다음에 다시 본다
        });
    };
    const schedule = () => {
      for (const e of pendingDeletes()) {
        if (inFlight.has(e.id) || timers.current.has(e.id)) { continue; }
        const wait = Math.max(0, e.at + RECOVER_AFTER_MS - Date.now());
        timers.current.set(e.id, window.setTimeout(() => check(e.id, e.name), wait));
      }
    };
    schedule();
    const off = onPendingDeletesChange(() => { void refreshAll(queryClient); schedule(); });
    const pendingTimers = timers.current;
    return () => { off(); for (const t of pendingTimers.values()) { window.clearTimeout(t); } pendingTimers.clear(); };
  }, [queryClient, toast]);
  return null;
}
