import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";

/**
 * 행을 눌러 그 자리에서 여는 편집 폼(정책 31 G6·G7): 열면 폼 맨 위 컨트롤에 포커스, Esc·취소·저장으로 닫으면
 * 연 행으로 포커스를 돌린다. 행(ListRow)에는 rowProps 를 liProps 로, 폼에는 formProps 를 준다.
 */
export function useInPlaceEdit(onCancel?: () => void) {
  const rowId = useId().replace(/[^a-zA-Z0-9_-]/g, "");
  const [editing, setEditing] = useState(false);
  const formRef = useRef<HTMLFormElement | null>(null);
  const backToRow = useRef(false);
  useEffect(() => {
    if (editing) {
      // 폼 맨 위 컨트롤부터: 공휴일은 날짜(달력 버튼), 일 종류는 이름 칸.
      formRef.current?.querySelector<HTMLElement>("input:not([type=hidden]), textarea, select, button")?.focus();
      return;
    }
    if (backToRow.current) {
      backToRow.current = false;
      document.querySelector<HTMLElement>(`[data-edit-row="${rowId}"] .fg-row__main`)?.focus();
    }
  }, [editing, rowId]);
  const close = () => { backToRow.current = true; setEditing(false); };
  const cancel = () => { onCancel?.(); close(); };
  // 폼 DOM 안에서 난 Esc 만: 포털로 뜬 달력 팝오버의 Esc 는 React 트리로 올라와도 그 팝오버만 닫는다.
  const onKeyDown = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key !== "Escape" || e.defaultPrevented || !formRef.current?.contains(e.target as Node)) { return; }
    e.preventDefault();
    cancel();
  };
  return {
    editing,
    open: () => setEditing(true),
    close,
    cancel,
    formProps: { ref: formRef, onKeyDown },
    rowProps: { "data-edit-row": rowId } as Record<string, string>,
  };
}
