import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { deleteOverride, deleteWeight, setRule, setWeight, type RuleParams, type SignalSettings, type WeightSettings } from "@/src/shared/api/state";
import type { Member } from "@/src/shared/api/team";
import { Button, EmptyState, List, ListRow, Section, Select, TextField, useConfirm, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SwitchRow } from "@/src/shared/ui/SwitchRow";
import { Loaded, ParamFields, ReasonField, ReasonSheet, useEditParam, useTuningSave } from "./shared";
import { RULES, TRAIT_AXES, ruleLabel, ruleSummary, traitLabel } from "./rules";
import { RowMenu } from "@/src/shared/ui/RowMenu";

/** "요약 · 사유: 「…」"(사유가 없으면 요약만). */
function withReason(t: ReturnType<typeof useT>, text: string, reason: string | null): string {
  return reason ? t("settings.criteria.with_reason_quoted", { text, reason }) : text;
}

/** 팀원별 덮어쓰기: 신호 규칙 · 성향 중요도를 이 팀원에게만 다르게. 행 ⋯ 로 지우기, 섹션 동작 "덮어쓰기 추가"(`?edit=override` 시트). */
export function OverrideSection({ signals, weights }: { signals: UseQueryResult<SignalSettings>; weights: UseQueryResult<WeightSettings> }) {
  const { open } = useEditParam();
  const confirm = useConfirm();
  const toast = useToast();
  const remove = useTuningSave();
  const t = useT();
  const ask = async (name: string, run: () => Promise<unknown>) => {
    const title = t("settings.criteria.override_clear_title", { name });
    if (!(await confirm({ title, description: t("settings.criteria.override_clear_desc"), confirmLabel: t("settings.criteria.clear"), tone: "danger" }))) { return; }
    remove.mutate(run, { onSuccess: () => toast.show(t("settings.criteria.override_cleared")) });
  };
  const what = t("settings.criteria.overrides");
  return (
    <Section title={what} action={<Button variant="ghost" size="sm" onClick={() => open("override")}>{t("settings.criteria.override_add")}</Button>}>
      <Loaded q={signals} what={what}>
        {(s) => (
          <Loaded q={weights} what={what}>
            {(w) => {
              const axisRows = w.rows.filter((r) => r.memberId !== null);
              if (s.overrides.length + axisRows.length === 0) { return <EmptyState title={t("settings.none_yet")} />; }
              return (
                <List aria-label={t("settings.criteria.override_list")}>
                  {s.overrides.map((o) => (
                    <ListRow key={`rule-${o.ruleKey}-${o.memberId}`} title={`${o.memberName} · ${ruleLabel(o.ruleKey)}`} metaLines={2}
                      meta={withReason(t, o.enabled ? ruleSummary(o.ruleKey, o.params) : t("settings.criteria.override_off"), o.reason)}
                      trailing={<RowMenu label={t("settings.more_of", { name: `${o.memberName} ${ruleLabel(o.ruleKey)}` })} items={[{ key: "del", label: t("settings.criteria.clear"), danger: true, leaves: true, onSelect: () => void ask(`${o.memberName} · ${ruleLabel(o.ruleKey)}`, () => deleteOverride(o.ruleKey, o.memberId ?? "")) }]} />} />
                  ))}
                  {axisRows.map((r) => (
                    <ListRow key={`axis-${r.axisKey}-${r.memberId}`} title={`${r.memberName} · ${t("settings.criteria.axis_importance", { axis: traitLabel(r.axisKey) })}`}
                      meta={t("settings.criteria.importance_meta", { value: r.importance ?? t("settings.criteria.importance_default") })}
                      trailing={<RowMenu label={t("settings.more_of", { name: `${r.memberName} ${traitLabel(r.axisKey)}` })} items={[{ key: "del", label: t("settings.criteria.clear"), danger: true, leaves: true, onSelect: () => void ask(`${r.memberName} · ${traitLabel(r.axisKey)}`, () => deleteWeight(r.axisKey, r.memberId)) }]} />} />
                  ))}
                </List>
              );
            }}
          </Loaded>
        )}
      </Loaded>
      <SaveError error={remove.error} className="mt-2" />
    </Section>
  );
}

const TARGET_RULE = "rule:";
const TARGET_AXIS = "axis:";

/** 덮어쓰기 추가 시트: 팀원 · 대상(신호 규칙 / 성향 중요도) · 값 · 사유(필수). */
export function OverrideSheet({ settings, members, close }: { settings: SignalSettings; members: Member[]; close: () => void }) {
  const [memberId, setMemberId] = useState("");
  const [target, setTarget] = useState(`${TARGET_RULE}state_low_streak`);
  const [enabled, setEnabled] = useState(true);
  const [params, setParams] = useState<RuleParams>(settings.base.find((b) => b.ruleKey === "state_low_streak")?.params ?? {});
  const [importance, setImportance] = useState(1);
  const [reason, setReason] = useState("");
  const save = useTuningSave();
  const toast = useToast();
  const t = useT();
  const isRule = target.startsWith(TARGET_RULE);
  const key = target.slice(isRule ? TARGET_RULE.length : TARGET_AXIS.length);
  const pick = (value: string) => {
    setTarget(value);
    if (value.startsWith(TARGET_RULE)) { setParams(settings.base.find((b) => b.ruleKey === value.slice(TARGET_RULE.length))?.params ?? {}); }
  };
  const run = () => (isRule ? setRule(key, { memberId, enabled, params, reason: reason.trim() }) : setWeight(key, { memberId, importance, reason: reason.trim() }));
  return (
    <ReasonSheet title={t("settings.criteria.override_add")} submitLabel={t("settings.criteria.override_save")} onClose={close} pending={save.isPending} error={save.error} disabled={!memberId || !reason.trim()}
      onSubmit={() => save.mutate(run, { onSuccess: () => { close(); toast.show(t("settings.criteria.override_saved")); } })}>
      <Select label={t("settings.member")} placeholder={t("settings.pick_member")} value={memberId} onValueChange={setMemberId} options={members.map((m) => ({ value: m.id, label: m.displayName }))} />
      <Select label={t("settings.criteria.target")} value={target} onValueChange={pick}
        options={[
          ...RULES.map((r) => ({ value: `${TARGET_RULE}${r.key}`, label: t("settings.criteria.target_rule", { label: t(r.label) }) })),
          ...TRAIT_AXES.map(([k, l]) => ({ value: `${TARGET_AXIS}${k}`, label: t("settings.criteria.target_axis", { label: t(l) }) })),
        ]} />
      {isRule ? (
        <>
          <SwitchRow label={t("settings.criteria.rule_on")} checked={enabled} onChange={setEnabled} />
          <ParamFields ruleKey={key} params={params} onChange={setParams} />
        </>
      ) : (
        <TextField label={t("settings.criteria.importance")} description={t("settings.criteria.importance_hint")} value={String(importance)} onValueChange={({ value }) => setImportance(Number(value))}
          inputProps={{ type: "number", inputMode: "decimal", min: 0, max: 3, step: 0.1 }} />
      )}
      <ReasonField required value={reason} onChange={setReason} />
    </ReasonSheet>
  );
}
