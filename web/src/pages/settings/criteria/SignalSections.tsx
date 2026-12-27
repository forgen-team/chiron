import { useState } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import {
  applyPreset, previewSignals, setRule, setStateLink, tuningKeys,
  type Preset, type RuleRow, type SignalSettings,
} from "@/src/shared/api/state";
import type { Member } from "@/src/shared/api/team";
import { Button, Chip, EmptyState, List, ListRow, Section, Select, Skeleton, Switch, TextField, useConfirm, useToast } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SwitchRow } from "@/src/shared/ui/SwitchRow";
import { ParamFields, ReasonField, ReasonSheet, Loaded, useEditParam, useTuningSave } from "./shared";
import { RULES, ruleLabel, ruleSummary } from "./rules";

const PRESETS: { key: Preset; hint: MessageKey }[] = [
  { key: "sensitive", hint: "settings.criteria.preset.sensitive_hint" },
  { key: "normal", hint: "settings.criteria.preset.normal_hint" },
  { key: "insensitive", hint: "settings.criteria.preset.insensitive_hint" },
];

const PRESET_LABEL: Record<Preset | "custom", MessageKey> = {
  sensitive: "settings.criteria.preset.sensitive", normal: "settings.criteria.preset.normal",
  insensitive: "settings.criteria.preset.insensitive", custom: "settings.criteria.preset.custom",
};

/** 신호: 프리셋 칩(`?edit=preset:<p>` 시트) · 규칙 행(스위치 = 바로 켜고 끔, 행 = `?edit=rule:<key>` 시트) · "신호를 기본값으로". */
export function SignalSection({ q }: { q: UseQueryResult<SignalSettings> }) {
  const { open } = useEditParam();
  const confirm = useConfirm();
  const toast = useToast();
  const save = useTuningSave();
  const t = useT();
  const reset = async () => {
    if (!(await confirm({ title: t("settings.criteria.reset_signals"), description: t("settings.criteria.reset_signals_desc"), confirmLabel: t("settings.criteria.to_default"), tone: "neutral" }))) { return; }
    save.mutate(() => applyPreset("normal", t("settings.criteria.to_default")), { onSuccess: () => toast.show(t("settings.criteria.reset_signals_done")) });
  };
  const toggle = (row: RuleRow, enabled: boolean) => save.mutate(() => setRule(row.ruleKey, { enabled, params: row.params, reason: "" }));
  return (
    <Section title={t("settings.criteria.signals")} description={q.data ? t("settings.criteria.signals_now", { preset: t(PRESET_LABEL[q.data.preset]) }) : undefined}>
      <Loaded q={q} what={t("settings.criteria.signals_what")}>
        {(s) => (
          <div className="flex flex-col gap-3">
            <div role="group" aria-label={t("settings.criteria.presets")} className="flex flex-wrap gap-2">
              {PRESETS.map((p) => (
                <Chip key={p.key} selected={s.preset === p.key} onSelectedChange={() => { if (s.preset !== p.key) { open(`preset:${p.key}`); } }}>{t(PRESET_LABEL[p.key])}</Chip>
              ))}
            </div>
            <List aria-label={t("settings.criteria.rules")}>
              {RULES.map((r) => {
                const row = s.base.find((b) => b.ruleKey === r.key);
                if (!row) { return null; }
                return (
                  <ListRow key={r.key} title={t(r.label)} metaLines={2} onClick={() => open(`rule:${r.key}`)}
                    meta={row.reason ? t("settings.criteria.with_reason", { text: ruleSummary(r.key, row.params), reason: row.reason }) : ruleSummary(r.key, row.params)}
                    trailing={<Switch checked={row.enabled} disabled={save.isPending} onCheckedChange={(on) => toggle(row, on)} inputProps={{ "aria-label": t(r.label) }} />} />
                );
              })}
            </List>
            <SaveError error={save.error} />
            <Button variant="ghost" size="sm" className="self-start" loading={save.isPending} onClick={() => void reset()}>{t("settings.criteria.reset_signals")}</Button>
          </div>
        )}
      </Loaded>
    </Section>
  );
}

/** 프리셋 시트: 사유(선택)와 함께 적용. */
export function PresetSheet({ preset, close }: { preset: Preset; close: () => void }) {
  const [reason, setReason] = useState("");
  const save = useTuningSave();
  const toast = useToast();
  const t = useT();
  const def = PRESETS.find((p) => p.key === preset);
  return (
    <ReasonSheet title={t("settings.criteria.preset_title", { preset: def ? t(PRESET_LABEL[def.key]) : preset })} description={def ? t(def.hint) : undefined}
      submitLabel={t("settings.criteria.change")} onClose={close}
      pending={save.isPending} error={save.error}
      onSubmit={() => save.mutate(() => applyPreset(preset, reason.trim()), { onSuccess: () => { close(); toast.show(t("settings.criteria.preset_done")); } })}>
      <ReasonField value={reason} onChange={setReason} />
    </ReasonSheet>
  );
}

/** 규칙 시트: 켜기 · 문턱 · 사유(선택). 고정 기준 규칙은 문턱 대신 설명 한 줄(기준). */
export function RuleSheet({ row, close }: { row: RuleRow; close: () => void }) {
  const [enabled, setEnabled] = useState(row.enabled);
  const [params, setParams] = useState(row.params);
  const [reason, setReason] = useState("");
  const save = useTuningSave();
  const toast = useToast();
  const t = useT();
  const fixed = RULES.find((r) => r.key === row.ruleKey)?.fields.length === 0;
  return (
    <ReasonSheet title={ruleLabel(row.ruleKey)} description={fixed ? ruleSummary(row.ruleKey, row.params) : undefined} submitLabel={t("settings.save")} onClose={close} pending={save.isPending} error={save.error}
      onSubmit={() => save.mutate(() => setRule(row.ruleKey, { enabled, params, reason: reason.trim() }), { onSuccess: () => { close(); toast.show(t("settings.criteria.rule_done")); } })}>
      <SwitchRow label={t("settings.criteria.rule_on")} checked={enabled} onChange={setEnabled} />
      <ParamFields ruleKey={row.ruleKey} params={params} onChange={setParams} />
      <ReasonField value={reason} onChange={setReason} />
    </ReasonSheet>
  );
}

/** 배분 연결: 상태가 나쁘면 범위만 넓힘(가운데 날짜는 그대로). 스위치 = 바로 저장, 행 = `?edit=link` 시트(넓히는 정도·사유). */
export function LinkSection({ q }: { q: UseQueryResult<SignalSettings> }) {
  const { open } = useEditParam();
  const save = useTuningSave();
  const t = useT();
  return (
    <Section title={t("settings.criteria.link")}>
      <Loaded q={q} what={t("settings.criteria.link")}>
        {(s) => (
          <>
            <List aria-label={t("settings.criteria.link")}>
              <ListRow title={t("settings.criteria.link_row")} meta={t("settings.criteria.link_meta", { factor: s.stateLink.sigmaFactor })} onClick={() => open("link")}
                trailing={(
                  <Switch checked={s.stateLink.enabled} disabled={save.isPending} inputProps={{ "aria-label": t("settings.criteria.link_row") }}
                    onCheckedChange={(on) => save.mutate(() => setStateLink({ enabled: on, sigmaFactor: s.stateLink.sigmaFactor, reason: "" }))} />
                )} />
            </List>
            <SaveError error={save.error} className="mt-2" />
          </>
        )}
      </Loaded>
    </Section>
  );
}

export function LinkSheet({ settings, close }: { settings: SignalSettings; close: () => void }) {
  const [enabled, setEnabled] = useState(settings.stateLink.enabled);
  const [factor, setFactor] = useState(settings.stateLink.sigmaFactor);
  const [reason, setReason] = useState("");
  const save = useTuningSave();
  const toast = useToast();
  const t = useT();
  return (
    <ReasonSheet title={t("settings.criteria.link")} submitLabel={t("settings.save")} onClose={close} pending={save.isPending} error={save.error}
      onSubmit={() => save.mutate(() => setStateLink({ enabled, sigmaFactor: factor, reason: reason.trim() }), { onSuccess: () => { close(); toast.show(t("settings.criteria.link_done")); } })}>
      <SwitchRow label={t("settings.criteria.link_row")} checked={enabled} onChange={setEnabled} />
      <TextField label={t("settings.criteria.link_factor")} description={t("settings.criteria.link_factor_hint")} value={String(factor)} onValueChange={({ value }) => setFactor(Number(value))}
        inputProps={{ type: "number", inputMode: "decimal", min: 1, max: 3, step: 0.1 }} />
      <ReasonField value={reason} onChange={setReason} />
    </ReasonSheet>
  );
}

/** 신호 미리 보기: 지금 설정이면 그 팀원에게 뜰 상태 신호(저장하지 않음). */
export function PreviewSection({ members }: { members: Member[] }) {
  const [memberId, setMemberId] = useState("");
  const preview = useQuery({ queryKey: tuningKeys.preview(memberId), queryFn: () => previewSignals(memberId), enabled: memberId !== "" });
  const t = useT();
  let body = null;
  if (memberId === "") {
    body = null;
  } else if (preview.isPending) {
    body = <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={2} /></div>;
  } else if (preview.isError) {
    body = <LoadError compact error={preview.error} onRetry={() => void preview.refetch()} retrying={preview.isFetching} />;
  } else if (preview.data.length === 0) {
    body = <EmptyState title={t("settings.criteria.preview_empty")} />;
  } else {
    body = (
      <List aria-label={t("settings.criteria.preview_list")}>
        {preview.data.map((s) => <ListRow key={s.Title + s.Rule} title={s.Title} metaLines={2} meta={s.Basis.join("\n")} />)}
      </List>
    );
  }
  return (
    <Section title={t("settings.criteria.preview")}>
      <div className="flex flex-col gap-3">
        <Select label={t("settings.criteria.preview_member")} className="sm:max-w-xs" placeholder={t("settings.pick_member")} value={memberId} onValueChange={setMemberId}
          options={members.map((m) => ({ value: m.id, label: m.displayName }))} />
        {body}
      </div>
    </Section>
  );
}
