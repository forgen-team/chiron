import { Check, Download, NotebookPen, Pencil, PencilLine, Plus, Printer, Settings, Trash2, UserMinus, type LucideIcon } from "lucide-react";
import type { ResolvedAction } from "@/src/app/pageActionsContext";
import { useState } from "react";
import { PageActions, useToastAvoid, type AppAction } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";

/** 셸 아이콘 이름(lucide kebab-case) → 그림. 셸 APP_NAV_ICONS 와 같은 이름만 쓴다. */
const ICONS: Record<string, LucideIcon> = {
  pencil: Pencil, "pencil-line": PencilLine, plus: Plus, "notebook-pen": NotebookPen, printer: Printer,
  check: Check, "trash-2": Trash2, download: Download, settings: Settings, "user-minus": UserMinus,
};

/** 셸에 넘기는 것과 같은 동작 → 키트 AppAction(아이콘만 이름 대신 그림). */
export function toKitActions(actions: ResolvedAction[]): AppAction[] {
  return actions.map((a) => {
    const Icon = a.icon ? ICONS[a.icon] : undefined;
    return {
      id: a.id, label: a.label, href: a.href, onSelect: a.onSelect, kind: a.kind, danger: a.danger,
      icon: Icon ? <Icon className="h-[18px] w-[18px]" aria-hidden="true" /> : undefined,
    };
  });
}

/**
 * 단독판 페이지 동작 = 키트 PageActions(셸과 같은 배치 규칙): 데스크톱은 글자 2 + "설정" + ⋯,
 * 폰은 아이콘 1 + ⋯, kind "more" 는 늘 ⋯, 위험은 ⋯ 맨 아래. 앱이 따로 배치하지 않는다.
 */
export function ActionMenu({ actions }: { actions: ResolvedAction[] }) {
  const t = useT();
  // 키트 Page 의 actions 줄처럼 토스트가 피할 줄로 알린다(키트 PageActions 는 스스로 알리지 않음) — 토스트가 [팀원 추가]·[설정]을 덮지 않게.
  const [row, setRow] = useState<HTMLDivElement | null>(null);
  useToastAvoid(row, "row");
  return (
    <div ref={setRow} className="ml-auto">
      <PageActions actions={toKitActions(actions)} moreLabel={t("common.more")} />
    </div>
  );
}
