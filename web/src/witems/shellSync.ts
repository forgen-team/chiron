import { useEffect, useMemo, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import type { CommandSpec } from "@/src/app/commands";
import { getWeek, weekKeys, weekTodoCount } from "@/src/shared/api/week";
import { shellHasCommands, witemsRuntime, type ShellCommand } from "@/src/shared/config/runtime";

/**
 * 명령 → 셸 명령. 일반 선택은 늘 onSelect(앱 라우터 이동 — RouteSync 가 셸 주소를 맞춘다),
 * 링크인 것만 href(basePath 기준 경로, 새 탭용)를 함께 준다.
 */
export function toShellCommands(specs: CommandSpec[], go: (to: string) => void): ShellCommand[] {
  return specs.map((s) => {
    const to = s.to;
    return {
      id: s.id, label: s.label, group: s.group, keywords: s.keywords,
      ...(s.link ? { href: to } : {}),
      onSelect: () => go(to),
    };
  });
}

/** 명령을 셸 ⌘K 에 등록한다(바뀔 때만). 셸이 setCommands 를 모르면 아무것도 하지 않는다(앱 ⌘K 가 대신). */
export function useShellCommands(specs: CommandSpec[]): void {
  const navigate = useNavigate();
  const navigateRef = useRef(navigate);
  navigateRef.current = navigate;
  const commands = useMemo(() => toShellCommands(specs, (to) => navigateRef.current(to)), [specs]);
  const sent = useRef("");
  useEffect(() => {
    if (!shellHasCommands()) { return; }
    const signature = JSON.stringify(commands.map(({ onSelect, ...rest }) => ({ ...rest, run: Boolean(onSelect) })));
    if (signature === sent.current) { return; }
    sent.current = signature;
    witemsRuntime()?.setCommands?.(commands);
  }, [commands]);
}

/**
 * 섹션 배지: 이번 주 = 이번 주 화면에 보이는 할 일 줄 수(weekTodoCount — 단독판 상단 탭 배지와 같은 계산). 키는 manifest nav.items 의 href.
 * 이번 주 화면과 같은 query 캐시를 써서, 그 화면에서 약속을 끝내거나 챙길 사람을 미루면 숫자도 따라 바뀐다.
 */
export function useShellBadges(): void {
  const enabled = typeof witemsRuntime()?.setBadges === "function";
  const week = useQuery({ queryKey: weekKeys.all, queryFn: getWeek, enabled });
  const total = week.data ? weekTodoCount(week.data) : 0;
  useEffect(() => {
    if (!enabled) { return; }
    witemsRuntime()?.setBadges?.({ "/": total });
  }, [enabled, total]);
}
