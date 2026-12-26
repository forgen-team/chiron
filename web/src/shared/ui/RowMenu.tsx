import { useRef } from "react";
import { Menu, type MenuEntry, type MenuItemDef, type MenuProps } from "@forgen-team/ui";
import { armFocusAfterRemoval } from "@/src/shared/lib/focusAfterRemoval";

/** 고르면 이 행이 목록에서 빠질 수 있는 항목(보관·삭제·넘기기 등). */
export type RowMenuItem = MenuItemDef & { leaves?: boolean };
export type RowMenuEntry = RowMenuItem | Exclude<MenuEntry, MenuItemDef>;

/**
 * 목록 행 끝 ⋯ — 키트 Menu 그대로에, `leaves` 항목을 고르면 행이 빠진 뒤 포커스를 다음 행 → 이전 행 → 목록 머리로 옮긴다(31 G6·G7).
 * 행 안(li)에 두어야 한다.
 */
export function RowMenu({ items, ...rest }: Omit<MenuProps, "items"> & { items: RowMenuEntry[] }) {
  const anchor = useRef<HTMLSpanElement | null>(null);
  const wrap = (item: RowMenuItem): MenuItemDef => {
    const { leaves, ...def } = item;
    if (!leaves || !def.onSelect) { return def; }
    const run = def.onSelect;
    return { ...def, onSelect: () => { armFocusAfterRemoval(anchor.current); run(); } };
  };
  // 구분선·묶음은 그대로(묶음 안 항목에는 leaves 를 쓰지 않는다).
  const wrapped = items.map((e): MenuEntry => ("type" in e ? e : wrap(e)));
  return <span ref={anchor} className="contents"><Menu {...rest} items={wrapped} /></span>;
}
