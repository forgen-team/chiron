import { forwardRef, type AnchorHTMLAttributes } from "react";
import { Link } from "react-router-dom";

export interface RouterLinkProps extends Omit<AnchorHTMLAttributes<HTMLAnchorElement>, "href"> {
  href: string;
}

/**
 * 키트의 `linkAs`(ListRow 등)는 Next Link 처럼 `href` 를 넘긴다 — React Router `Link`(`to`)로 옮긴다.
 * 사용: `<ListRow href="/settings/slack" linkAs={RouterLink} … />`. Witems 의 MemoryRouter 에서도 앱 안에서 이동한다.
 */
export const RouterLink = forwardRef<HTMLAnchorElement, RouterLinkProps>(function RouterLink({ href, ...props }, ref) {
  return <Link ref={ref} to={href} {...props} />;
});
