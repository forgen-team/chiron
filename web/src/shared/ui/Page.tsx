import type { ReactNode } from "react";
import { ChevronLeft } from "lucide-react";
import { Link } from "react-router-dom";
import { ClaudeStatusBanner } from "@/src/app/ClaudeStatusBanner";
import { useRegisterPageWidth } from "@/src/app/pageWidthContext";
import { isWitems } from "@/src/shared/config/runtime";
import { cn } from "@/src/shared/lib/cn";
import { PAGE_WIDTH_MAX, pageWidthOfKind, shellCenterClass, type PageKind, type PageWidth } from "@wooo-jin/ui";
import { PageHeader, useHeaderActions } from "./PageHeader";

/** 화면 종류(키트 PageKind, 정책 20 §7): read 768(읽기·폼·설정·면담 흐름) · split 1440(목록+상세·홈·대시보드) · canvas 상한 없음. */
export type { PageKind };

/** 셸·단독판 틀에 알리는 화면 폭 이름(setPageWidth) — 키트 PageWidth(종류의 폭 + 읽기 폭 reading). */
export type ScreenWidth = PageWidth;

/**
 * 섹션 화면(오늘·팀원·팀원 상세·배분·근거 후보·연습 적중률·피드백)의 종류 — 목록+상세·대시보드(split, 1440).
 * 섹션을 옮겨도 본문 폭이 튀지 않고, 넓은 화면에서 목록·표가 남는 자리를 쓴다. 설정·폼·면담 흐름은 read.
 */
export const SECTION_KIND = "split" satisfies PageKind;

export interface PageProps {
  /** 화면 제목. 단독판은 h1 로 그리고, Witems 는 셸이 그리므로(UI-PAGE-LAYOUT) 영역 이름(aria-label)으로만 쓴다. */
  title: string;
  /** 제목 옆 상태 배지(함께 일하지 않음·끝남 등) — 셸 안에서도 본문 첫 줄에 그린다. */
  badge?: ReactNode;
  /** 하위 화면의 위 단계 링크(예: { to: "/settings", label: "chiron 설정" }). 단독판만 그린다 — Witems 는 셸이 ← 를 그린다. */
  back?: { to: string; label: string };
  /** 머리줄 위(맨 위)에 둘 것 — 팀원 페이지의 '← 구역'·경로 줄(PathBar). 두 모드 모두 그린다. */
  top?: ReactNode;
  /** 머리줄 오른쪽에 붙일 것(탭 등). 대부분은 비운다. */
  header?: ReactNode;
  /** 화면 종류(기본 read). 폭은 키트가 정한다(read 768 · split 1440 · canvas 상한 없음). */
  kind?: PageKind;
  /** 긴 읽기 글(면담 기록 원문 등) — 두 모드 모두 폭을 키트 읽기 폭(--reading-measure)으로 묶는다. */
  reading?: boolean;
  /** Claude 를 쓰는 화면(후보 뽑기·연습·판단 점검·피드백 초안 등)이면 true — 머리 바로 아래에 Claude 상태 안내(못 쓸 때만, 닫을 수 있음)를 이 화면 폭으로 둔다. */
  ai?: boolean;
  className?: string;
  children: ReactNode;
}

/**
 * 모든 화면의 바깥 틀. 페이지 동작은 넘기지 않는다 — pageActionsFor(목록) + usePageActionHandlers(실행)가 정하고 머리줄·셸이 그린다.
 * 모든 화면의 바깥 틀. 화면은 직접 `mx-auto max-w-*` 나 h1 을 쓰지 않고 이것만 쓴다.
 * - Witems: 셸 본문(AppHost, 폭 제한 없음·셸 여백) 안에서 종류의 폭, 시작선은 한 틀(1440 을 앱 자리 가운데) 왼쪽 — 키트 shellCenterClass,
 *   셸 머리줄과 같은 틀이라 화면 종류가 바뀌어도 시작선이 움직이지 않는다(정책 20 §7 C-8 개정 2, 2026-12-02). h1·← 없음(셸이 그림).
 * - 단독판: 같은 폭, 시작선은 키트 AppFrame 한 틀(1440 을 창 가운데 둔 왼쪽)에 붙인다(mr-auto, 정책 20 §7 개정 3 · 감사 M1) + h1 + back 링크.
 */
export function Page({ title, badge, back, top, header, kind = "read", reading = false, ai = false, className, children }: PageProps) {
  const witems = isWitems();
  const width: ScreenWidth = reading ? "reading" : pageWidthOfKind(kind);
  // 셸(머리줄·단독판 틀)이 이 화면 폭에 맞추도록 알린다. 읽기 폭이면 "reading".
  useRegisterPageWidth(width);
  const maxWidth = PAGE_WIDTH_MAX[width];
  const backLink = witems ? undefined : back;
  // 셸이 동작을 그리지 못하는 구버전 셸이면 머리줄에 동작을 둔다.
  const headActions = useHeaderActions().length > 0;
  const showHead = !witems || Boolean(backLink) || Boolean(header) || Boolean(badge) || headActions;
  return (
    <section
      aria-label={witems ? title : undefined}
      aria-labelledby={witems ? undefined : "screen-title"}
      className={cn(
        "flex w-full min-w-0 flex-col gap-6 py-2",
        maxWidth && (witems ? shellCenterClass(width) : "mr-auto"),
        className,
      )}
      data-page-kind={kind}
      style={maxWidth ? { maxWidth } : undefined}
    >
      {top}
      {showHead ? (
        <div className="flex flex-col gap-1">
          {backLink ? (
            <Link to={backLink.to} className="-ml-2 inline-flex min-h-touch w-fit items-center gap-1 px-2 text-sm text-fg-secondary hover:text-fg">
              <ChevronLeft className="h-4 w-4" aria-hidden="true" />{backLink.label}
            </Link>
          ) : null}
          <PageHeader title={title} badge={badge}>{header}</PageHeader>
        </div>
      ) : null}
      {ai ? <ClaudeStatusBanner /> : null}
      {children}
    </section>
  );
}
