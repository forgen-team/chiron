import type { ReactNode } from "react";
import { cn } from "@/src/shared/lib/cn";

interface RowItemProps {
  /** 기본 li. 목록 밖 한 덩어리(점검 결과 등)는 article. */
  as?: "li" | "article";
  className?: string;
  children: ReactNode;
  "aria-label"?: string;
}

/**
 * 펼쳐지는 목록 행: 키트 List 안에서 ListRow 와 같은 구분선·여백을 쓰되, 행 아래에 버튼 줄·짧은 폼을 붙일 수 있다.
 * (ListRow 는 한 줄 슬롯만 있어 행 안 폼을 담지 못한다.) 여백·글자 크기는 className 으로 덧씌운다(예: "gap-1 text-sm").
 */
export function RowItem({ as: Tag = "li", className, children, ...props }: RowItemProps) {
  return <Tag className={cn("flex flex-col gap-2 border-b border-line py-3 last:border-b-0", className)} {...props}>{children}</Tag>;
}
