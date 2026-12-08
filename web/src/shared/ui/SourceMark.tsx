import { cn } from "@/src/shared/lib/cn";

/** 출처 글자: s = 슬랙, g = 코드 호스트(GitHub·GitLab·Bitbucket), j = Jira, c = 캘린더, m = 1:1, x = 그 밖(연결 안 됨·볼 수 없는 곳), n = 지원하지 않는 곳(연결 화면 Figma·Notion). */
export type SourceMarkKind = "s" | "g" | "j" | "c" | "m" | "x" | "n";

const LETTER: Record<SourceMarkKind, string> = { s: "S", g: "G", j: "J", c: "C", m: "1", x: "?", n: "–" };

/** 코드 호스트를 서로 가르는 글자(연결 화면처럼 호스트가 나란히 놓일 때). 색은 모두 g. 로고 파일은 쓰지 않는다. */
export const CODE_HOST_LETTERS = { github: "GH", gitlab: "GL", bitbucket: "BB" } as const;

/**
 * 출처 점(시안 v5 `.src`): 작은 네모에 글자 하나. 색은 globals.css 의 --src-*(1:1 은 강조색, 그 밖은 흐린 색).
 * letters 로 글자를 바꿀 수 있다(코드 호스트 GH·GL·BB). 뜻은 옆 글자가 말하므로 읽기 프로그램에는 숨긴다(label 을 주면 title·aria-label 로 읽힌다).
 */
export function SourceMark({ kind, size = "sm", label, letters }: { kind: SourceMarkKind; size?: "sm" | "lg"; label?: string; letters?: string }) {
  const tone = kind === "m" ? "bg-accent-solid text-fg-inverse" : kind === "x" || kind === "n" ? "bg-line text-fg-muted" : `src-mark--${kind}`;
  return (
    <span className={cn("src-mark", tone, size === "lg" ? "h-10 w-10 text-base" : "h-[18px] w-[18px] text-xs")}
      {...(label ? { title: label, "aria-label": label, role: "img" } : { "aria-hidden": true })}>
      {letters ?? LETTER[kind]}
    </span>
  );
}
