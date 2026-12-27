import { useEffect, useRef, useState } from "react";
import { useBlocker } from "react-router-dom";
import { useConfirm } from "@forgen-team/ui";
import type { MeetingItem } from "@/src/shared/api/meetings";
import { witemsRuntime } from "@/src/shared/config/runtime";
import { t as tNow } from "@/src/shared/i18n";
import type { AnswerNotes } from "./OneOnOneRun";

/**
 * 저장 전 답 요지(칸을 벗어나면 저장). 입력 중인 값은 ref 가 진실의 원천이라 이탈 가드가 렌더를 기다리지 않고
 * 바로 읽고(pendingNow) 떠나기 전에 저장할 수 있다(flush). 키보드·제스처 뒤로처럼 칸을 벗어나지 않고 화면이 사라지는 경우를 막는다.
 */
export function usePendingNotes(save: (item: MeetingItem, value: string) => Promise<unknown>) {
  const drafts = useRef(new Map<string, { item: MeetingItem; value: string }>());
  const [pending, setPending] = useState(0);
  const sync = () => setPending(drafts.current.size);
  const saveRef = useRef(save);
  saveRef.current = save;
  const saveNote = async (item: MeetingItem, value: string) => {
    await saveRef.current(item, value);
    const cur = drafts.current.get(item.scenarioId);
    if (cur && cur.value === value) { drafts.current.delete(item.scenarioId); sync(); }
  };
  const flush = async () => {
    await Promise.all([...drafts.current.values()].map((d) => saveNote(d.item, d.value)));
  };
  const handlers: AnswerNotes = {
    onChange: (item, value) => {
      if (value === (item.answerNote ?? "")) { drafts.current.delete(item.scenarioId); } else { drafts.current.set(item.scenarioId, { item, value }); }
      sync();
    },
    onSave: (item, value) => { void saveNote(item, value).catch(() => undefined); },
  };
  return { pending, pendingNow: () => drafts.current.size, flush, handlers };
}

interface LeaveOptions {
  /** 떠나기 전에 저장할 수 있는 것(답 요지)을 저장 */
  flush: () => Promise<unknown>;
  /** 그래도 남는 저장 안 한 변경이 있나(렌더를 기다리지 않는 지금 값) */
  stillDirty: () => boolean;
}

/** 떠나기 확인 창 — 물을 때 지금 언어로. */
function leaveConfirm() {
  return { title: tNow("meetings.leave_title"), confirmLabel: tNow("meetings.leave"), cancelLabel: tNow("meetings.stay"), tone: "danger" } as const;
}

/**
 * 면담 이탈 가드: 저장 안 한 기록이 있으면
 * - 앱 안 이동(링크·페이지 동작·⌘K) — useBlocker → 확인 창.
 * - 셸 쪽 이동(셸 링크·브라우저 뒤로/앞으로) — 셸이 주소를 바꾸기 전에 묻는 ctx.setLeaveGuard. 셸이 허락받고 옮긴 뒤
 *   onRouteChange 로 들어오는 같은 이동은 다시 묻지 않는다(shellApproved). setLeaveGuard 가 없는 옛 셸은 useBlocker 가 막고
 *   routeSync 가 셸 주소를 되돌린다.
 * - 탭 닫기·새로고침 — beforeunload.
 */
export function useLeaveGuard(dirty: boolean, options: LeaveOptions) {
  const confirm = useConfirm();
  const leaving = useRef(false);
  const shellApproved = useRef(false);
  const opts = useRef(options);
  opts.current = options;
  /** 떠나도 되나: 저장할 수 있는 것은 먼저 저장하고, 그래도 남으면 묻는다. 저장이 실패하면 남은 것으로 보고 묻는다. */
  const decide = async () => {
    await opts.current.flush().catch(() => undefined);
    if (!opts.current.stillDirty()) { return true; }
    return confirm(leaveConfirm());
  };
  const decideRef = useRef(decide);
  decideRef.current = decide;
  useEffect(() => {
    const setGuard = witemsRuntime()?.setLeaveGuard;
    if (!setGuard) { return; }
    if (!dirty) { setGuard(null); return; }
    setGuard(async () => {
      if (leaving.current) { return true; }
      const ok = await decideRef.current();
      if (ok) { shellApproved.current = true; }
      return ok;
    });
    return () => setGuard(null);
  }, [dirty, confirm]);
  useEffect(() => {
    if (!dirty) { return; }
    const onBeforeUnload = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = ""; };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);

  const blocker = useBlocker(({ currentLocation, nextLocation }) =>
    dirty && !leaving.current && !shellApproved.current && currentLocation.pathname !== nextLocation.pathname);
  const latest = useRef(blocker);
  latest.current = blocker;
  const asking = useRef(false);
  useEffect(() => {
    // StrictMode 의 effect 두 번 실행에도 확인 창은 한 번만
    if (blocker.state !== "blocked" || asking.current) { return; }
    asking.current = true;
    void decideRef.current().then((ok) => {
      asking.current = false;
      const now = latest.current;
      if (now.state !== "blocked") { return; }
      if (ok) { now.proceed(); } else { now.reset(); }
    });
  }, [blocker.state, confirm]);
  return leaving;
}

