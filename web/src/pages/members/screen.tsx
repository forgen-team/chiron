import type { ReactNode } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { Button } from "@forgen-team/ui";
import { RouterLink } from "@/src/shared/ui/RouterLink";

/** 주소 검색값 도우미: 필터는 replace, 탭·시트·패널 열기는 push. */
export function useScreenParams() {
  const [params] = useSearchParams();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const href = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null) { next.delete(k); } else { next.set(k, v); }
    }
    const query = next.toString();
    return query ? `${pathname}?${query}` : pathname;
  };
  const go = (changes: Record<string, string | null>, replace = false) => navigate(href(changes), { replace });
  return { params, href, go };
}

/** 섹션 머리 오른쪽 글자 링크("섹션에 대한 동작"). */
export function SectionLink({ href, children }: { href: string; children: ReactNode }) {
  return <Button asChild variant="ghost" size="sm"><RouterLink href={href}>{children}</RouterLink></Button>;
}
