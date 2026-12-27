import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { errorMessage } from "@/src/shared/api/client";
import type { Finding } from "@/src/shared/api/meetings";
import { addException, addPseudonym, getPseudonyms, pseudonymKeys } from "@/src/shared/api/pseudonyms";
import { Button } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";

interface HoldNoticeProps {
  held: boolean;
  findings: Finding[];
  busy: boolean;
  onRetry: () => void;
}

/**
 * 전송 보류·중단 안내. 보류: 사전에 없는 이름 후보마다 "등록할까요 / 이름이 아니에요".
 * 중단: 사전 표기나 연락처가 남은 것 — 사전을 고치러 가게 한다. 어느 쪽이든 아무것도 보내지 않았다.
 * 저장된 보류(새로 고친 뒤)는 그사이 사전에 넣은 이름이 있을 수 있어, 보류면 사전을 읽어 이미 정리한 것은 정리됨으로 보인다.
 */
export function HoldNotice({ held, findings, busy, onRetry }: HoldNoticeProps) {
  const t = useT();
  const [marked, setMarked] = useState<Record<string, string>>({});
  const dict = useQuery({ queryKey: pseudonymKeys.dict, queryFn: getPseudonyms, enabled: held });
  const done: Record<string, string> = {};
  for (const f of findings) {
    const entry = dict.data?.entries.find((e) => e.surface === f.text);
    const known = entry ? (entry.kind === "person" ? t("meetings.hold.registered") : t("meetings.hold.in_dict"))
      : dict.data?.exceptions.some((x) => x.word === f.text) ? t("meetings.hold.not_name") : undefined;
    const label = marked[f.text] ?? (held ? known : undefined);
    if (label) { done[f.text] = label; }
  }
  const pending = findings.filter((f) => !done[f.text]);
  return (
    <section aria-label={t("meetings.hold.label")} className="flex flex-col gap-2 border border-line bg-warning-subtle p-3 text-sm">
      <p className="text-fg">
        {held ? t("meetings.hold.held") : t("meetings.hold.blocked")}
      </p>
      <ul className="flex flex-col gap-2">
        {findings.map((f) => (
          <li key={f.kind + f.text} className="flex flex-wrap items-center gap-2">
            <span className="font-medium text-fg">{t("meetings.quoted", { text: f.text })}</span>
            {done[f.text] ? <span className="text-fg-secondary">{done[f.text]}</span>
              : held ? <Resolve word={f.text} onDone={(label) => setMarked((d) => ({ ...d, [f.text]: label }))} /> : null}
          </li>
        ))}
      </ul>
      {held ? (
        <Button variant="secondary" className="self-start" loading={busy} disabled={pending.length > 0} onClick={onRetry}>{t("meetings.suggest_again")}</Button>
      ) : (
        <Button asChild variant="secondary" className="self-start"><Link to="/settings/pseudonyms">{t("meetings.hold.check_dict")}</Link></Button>
      )}
    </section>
  );
}

function Resolve({ word, onDone }: { word: string; onDone: (label: string) => void }) {
  const t = useT();
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: pseudonymKeys.dict });
  const register = useMutation({ mutationFn: () => addPseudonym({ kind: "person", surface: word }), onSuccess: async () => { await refresh(); onDone(t("meetings.hold.registered")); } });
  const except = useMutation({ mutationFn: () => addException(word), onSuccess: async () => { await refresh(); onDone(t("meetings.hold.not_name")); } });
  const error = register.error ?? except.error;
  return (
    <>
      <Button variant="secondary" size="sm" loading={register.isPending} onClick={() => register.mutate()}>{t("meetings.hold.register")}</Button>
      <Button variant="ghost" size="sm" loading={except.isPending} onClick={() => except.mutate()}>{t("meetings.hold.not_name_button")}</Button>
      {error ? <span role="alert" className="text-sm text-danger">{errorMessage(error)}</span> : null}
    </>
  );
}
