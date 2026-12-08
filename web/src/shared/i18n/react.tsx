import { useCallback, useEffect, useSyncExternalStore, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { getStatus } from "@/src/shared/api/client";
import { getLang, setLang, subscribeLang, tIn, toLang, type Lang, type Params } from "./core";
import type { MessageKey } from "./dict";

/** 지금 화면 언어. 바뀌면 이 컴포넌트를 다시 그린다. */
export function useLang(): Lang {
  return useSyncExternalStore(subscribeLang, getLang, getLang);
}

/** 컴포넌트용 t — 언어가 바뀌면 새 함수가 되어(useMemo 의존성에 넣을 수 있다) 다시 그린다. */
export function useT(): (key: MessageKey, params?: Params) => string {
  const lang = useLang();
  return useCallback((key: MessageKey, params?: Params) => tIn(lang, key, params), [lang]);
}

/**
 * 서버 언어 따르기: /v1/status 의 lang(서버 i18n.Lang() — CHIRON_LANG·로캘)을 받으면 화면 언어를 맞춘다.
 * 서버·CLI·API 오류·AI 출력·화면이 한 언어가 된다. lang 이 없는 옛 서버면 추정한 언어를 그대로 둔다.
 * status query 는 Claude 배너와 같은 것(["status"])을 함께 쓴다.
 */
export function LangProvider({ children }: { children: ReactNode }) {
  const { data } = useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000 });
  const serverLang = toLang(data?.lang);
  useEffect(() => {
    if (serverLang) { setLang(serverLang); }
  }, [serverLang]);
  return <>{children}</>;
}
