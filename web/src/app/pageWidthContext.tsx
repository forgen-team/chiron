import { createContext, useContext, useLayoutEffect, useMemo, useState, type ReactNode } from "react";
import type { ScreenWidth } from "@/src/shared/ui/Page";

/**
 * 화면(Page)이 쓰는 폭 이름을 셸 쪽으로 올리는 자리(페이지 동작 등록과 같은 방식: 화면 → 셸).
 * 값은 ui Page width 와 같은 이름이고, 읽기 폭(reading)이면 "reading". Witems 셸에는 ctx.setPageWidth 로,
 * 단독판 틀(AppShell)은 상단 바·섹션 탭 줄 폭을 같은 값에 맞추는 데 쓴다.
 * 화면이 바뀌면 이전 Page 의 정리(null)와 새 Page 의 등록이 한 번에 묶여 처리되므로 셸은 중간의 null 을 보지 않는다.
 */
interface Registry {
  current: ScreenWidth | null;
  set: (width: ScreenWidth | null) => void;
}

const WidthContext = createContext<Registry | null>(null);

export function PageWidthProvider({ children }: { children: ReactNode }) {
  const [current, set] = useState<ScreenWidth | null>(null);
  const value = useMemo(() => ({ current, set }), [current]);
  return <WidthContext.Provider value={value}>{children}</WidthContext.Provider>;
}

/** Page 가 쓴다: 그리는 동안 이 화면의 폭을 알린다(떠나면 지움). 그리기 전에 알려 폭이 한 박자 늦지 않게 한다. */
export function useRegisterPageWidth(width: ScreenWidth): void {
  const set = useContext(WidthContext)?.set;
  useLayoutEffect(() => {
    if (!set) { return; }
    set(width);
    return () => set(null);
  }, [set, width]);
}

/** 지금 화면이 알린 폭(화면이 없거나 아직 없으면 null). */
export function useRegisteredPageWidth(): ScreenWidth | null {
  return useContext(WidthContext)?.current ?? null;
}
