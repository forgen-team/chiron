import { Link } from "react-router-dom";
import type { PrepContext } from "@/src/shared/api/scenarios";
import { Button } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { KIND_SHORT } from "./labels";
import { stateCheckLine } from "./PrepContextLines";
import type { PrepRow } from "./PrepItems";

interface PrintProps {
  /** 종이 위 제목("지은 님 면담 12/3(수)") */
  heading: string;
  questions: PrepRow[];
  observations: PrepRow[];
  /** 준비 맥락(준비 중인 면담일 때만) */
  context: PrepContext | null;
  backTo: string;
}

/**
 * 인쇄용 보기(?print=1): 버튼·이유 없이 질문과 관찰 과제만, 면담 중 적을 빈 줄과 함께.
 * 인쇄할 종이 한 장이라 Page 틀(뒤로·h1)을 쓰지 않고 제목을 종이 안에 직접 둔다(Witems 에서도 인쇄물에 이름이 남게).
 */
export function PrepPrintView({ heading, questions, observations, context, backTo }: PrintProps) {
  const t = useT();
  return (
    <article aria-label={t("app.action.meeting_print")} className="mx-auto flex w-full max-w-2xl flex-col gap-4 bg-canvas py-2 text-fg">
      <div className="flex gap-2 print:hidden">
        <Button variant="primary" onClick={() => window.print()}>{t("prep.print.print")}</Button>
        <Button asChild variant="ghost"><Link to={backTo}>{t("prep.print.back")}</Link></Button>
      </div>
      <h2 className="text-xl font-semibold">{heading}</h2>
      <section className="flex flex-col gap-3">
        <h3 className="text-sm font-medium text-fg-secondary">{t("prep.print.questions")}</h3>
        <ol className="flex flex-col gap-4">
          {questions.map((q, i) => (
            <li key={q.scenarioId} className="flex flex-col gap-1 break-inside-avoid">
              <p>{i + 1}. {q.text}</p>
              <p className="text-xs text-fg-muted">{q.axisLabel} · {KIND_SHORT[q.kind] ?? q.kind}</p>
              <div className="h-12 border-b border-dashed border-line" aria-hidden="true" />
            </li>
          ))}
        </ol>
      </section>
      {observations.length > 0 ? (
        <section className="flex flex-col gap-2">
          <h3 className="text-sm font-medium text-fg-secondary">{t("prep.print.observe")}</h3>
          <ul className="flex flex-col gap-1">
            {observations.map((o) => <li key={o.scenarioId}>☐ {o.text} <span className="text-xs text-fg-muted">({o.axisLabel})</span></li>)}
          </ul>
        </section>
      ) : null}
      {context ? <p className="text-sm text-fg-secondary">{stateCheckLine(context)}</p> : null}
      <p className="text-sm text-fg-secondary">{t("prep.print.closing", { prompt: t("prep.state_check_prompt") })}</p>
    </article>
  );
}
