import { useEffect, useId, useRef, useState, type FormEvent, type RefObject } from "react";
import type { SlackPerson } from "@/src/shared/api/slack";
import type { JobFamily, Member } from "@/src/shared/api/team";
import { Button, Checkbox, Select, Sheet, TextField } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { touchLink } from "@/src/shared/ui/links";
import { DayField } from "@/src/shared/ui/DayField";
import { CodeAccountPicker } from "./CodeAccountPicker";
import { JOB_LABEL } from "./labels";
import { SlackPersonPicker } from "./SlackPersonPicker";

export interface MemberFormValues {
  displayName: string;
  /** 부르는 이름·별칭(선택) — 새 팀원만. AI 로 보낼 때 가릴 이름(가명 처리)에 같이 넣는다 */
  alias: string;
  role: string;
  startedWithAt: string;
  meetingCadenceDays: number;
  /** 직군, "" = 미정(배분 대상 아님) */
  jobFamily: JobFamily | "";
  /** 슬랙 사용자 ID(U…), 비우면 슬랙에서 가져오지 않음 */
  slackName: string;
  /** GitHub 로그인 — 활동(PR·리뷰) 읽기와 '만든 기능의 피드백'. 비우면 둘 다 하지 않음 */
  githubLogin: string;
  /** Jira accountId 또는 이메일, 비우면 슬랙 이메일로 찾음 */
  jiraAccount: string;
  /** GitLab username — 그 호스트가 켜져 있을 때만 칸이 보인다. 비우면 연결 안 함 */
  gitlabAccount: string;
  /** Bitbucket account_id·user slug — 그 호스트가 켜져 있을 때만 칸이 보인다 */
  bitbucketAccount: string;
  /** 캘린더 이메일, 비우면 슬랙 사람 목록의 이메일로 1:1 일정을 맞춤(캘린더 연결) */
  calendarEmail: string;
}

interface MemberFormProps {
  /** 패널 제목("팀원 추가" / "정보 고치기") */
  title: string;
  initial?: Member;
  /** 첫 사용에 원칙을 아직 확인하지 않았을 때만 원칙 확인 체크를 보인다. */
  askPrinciples: boolean;
  /** 처음부터 '슬랙 연결' 칸을 펼친다(사람 탭 빈 상태의 [슬랙 ID 넣기] → `?edit=slack`). */
  slackFirst?: boolean;
  /** 아직 보낼 수 없음(원칙 확인 여부를 읽는 중 등) — 제출 단추만 잠근다. */
  waiting?: boolean;
  submitLabel: string;
  busy: boolean;
  error: string | null;
  onSubmit: (values: MemberFormValues) => void;
  onClose: () => void;
}

/**
 * 팀원 추가·정보 고치기 옆 패널(1024+ 옆, 폰 하단 시트) — 첫 칸은 이름, 슬랙 사용자 검색·ID 는 접힌 '슬랙 연결' 안.
 * 슬랙에서 고르면 새 팀원은 이름·슬랙 ID·별칭(표시명)·역할(직함, 비어 있을 때만)이, 정보 고치기는 슬랙 ID(·빈 역할)만 채워진다.
 * 슬랙을 안 쓰면 아래 칸에 직접 적는다.
 */
export function MemberForm({ title, initial, askPrinciples, slackFirst = false, waiting = false, submitLabel, busy, error, onSubmit, onClose }: MemberFormProps) {
  const t = useT();
  const formId = useId();
  const [values, setValues] = useState<MemberFormValues>({
    displayName: initial?.displayName ?? "",
    alias: "",
    role: initial?.role ?? "",
    // 날짜 입력칸 값(YYYY-MM-DD) — 화면 문구가 아니라 입력 형식이다.
    startedWithAt: initial?.startedWithAt?.slice(0, 10) ?? "",
    meetingCadenceDays: initial?.meetingCadenceDays ?? 14,
    jobFamily: initial?.jobFamily ?? "",
    slackName: initial?.slackName ?? "",
    githubLogin: initial?.githubLogin ?? "",
    jiraAccount: initial?.jiraAccount ?? "",
    gitlabAccount: initial?.gitlabAccount ?? "",
    bitbucketAccount: initial?.bitbucketAccount ?? "",
    calendarEmail: initial?.calendarEmail ?? "",
  });
  const [ack, setAck] = useState(false);
  const [slackOpen, setSlackOpen] = useState(slackFirst);
  // 슬랙에서 고른 사람의 이메일 — 코드 호스트 계정 후보를 이름이 비슷한 순으로 올릴 때만 쓴다(저장하지 않음).
  const [slackEmail, setSlackEmail] = useState("");
  const set = <K extends keyof MemberFormValues>(key: K, value: MemberFormValues[K]) => setValues((v) => ({ ...v, [key]: value }));
  const pick = (p: SlackPerson) => { setSlackEmail(p.email ?? ""); setValues((v) => ({
    ...v,
    slackName: p.id,
    role: v.role.trim() ? v.role : (p.title ?? ""),
    ...(initial ? {} : { displayName: p.name, alias: v.alias.trim() ? v.alias : (p.displayName ?? "") }),
  })); };
  const hints = [values.displayName, values.alias, emailLocal(slackEmail), emailLocal(values.calendarEmail)];
  const formRef = useRef<HTMLFormElement | null>(null);
  useFirstFocus(formRef);
  const blocked = waiting || !values.displayName.trim() || (askPrinciples && !ack);
  const submit = (event?: FormEvent) => { event?.preventDefault(); if (!blocked) { onSubmit(values); } };
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={title} desktop="side"
      footer={(
        <>
          <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
          <Button type="submit" form={formId} variant="primary" loading={busy} disabled={blocked}>{submitLabel}</Button>
        </>
      )}>
      <form ref={formRef} id={formId} aria-label={title} onSubmit={submit} className="flex flex-col gap-4">
        <TextField label={t("members.form.name")} required value={values.displayName} onValueChange={({ value }) => set("displayName", value)} inputProps={{ maxLength: 60 }} />
        {initial ? null : (
          <TextField label={t("members.form.alias")} description={t("members.form.alias_hint")}
            value={values.alias} onValueChange={({ value }) => set("alias", value)} inputProps={{ maxLength: 60 }} />
        )}
        <TextField label={t("members.form.role")} placeholder={t("members.form.role_example")} value={values.role} onValueChange={({ value }) => set("role", value)} inputProps={{ maxLength: 60 }} />
        <Select label={t("members.form.job")} description={t("members.form.job_hint")} value={values.jobFamily}
          onValueChange={(v) => set("jobFamily", v as JobFamily | "")}
          options={[{ value: "", label: t("members.job.unset") }, ...(Object.keys(JOB_LABEL) as JobFamily[]).map((k) => ({ value: k, label: JOB_LABEL[k] }))]} />
        <DayField label={t("members.form.started")} clearable value={values.startedWithAt} onChange={(day) => set("startedWithAt", day)} />
        <TextField label={t("members.form.cadence")} description={t("members.form.cadence_hint")} value={String(values.meetingCadenceDays)}
          onValueChange={({ value }) => set("meetingCadenceDays", Number(value))} inputProps={{ type: "number", inputMode: "numeric", min: 1, max: 365 }} />
        {/* 슬랙 연결은 접힌 보조 칸: 첫 칸은 이름이고, 슬랙 검색·켜기 권유는 펼쳤을 때만(추가·고치기 같은 순서). */}
        {/* 링크 모양 버튼: 글자 시작선이 위 칸 레이블과 같다(ghost 버튼은 안쪽 여백만큼 들어갔다, G4). 높이는 터치 44. */}
        <button type="button" className={`${touchLink} self-start`} aria-expanded={slackOpen} onClick={() => setSlackOpen(!slackOpen)}>
          {slackOpen ? t("members.form.slack_close") : values.slackName.trim() ? t("members.form.slack_linked", { id: values.slackName.trim() }) : t("members.form.slack_open")}
        </button>
        {slackOpen ? (
          <div className="flex flex-col gap-4">
            <SlackPersonPicker selectedId={values.slackName.trim()} onPick={pick} offerSwitch={!initial} />
            <TextField label={t("members.form.slack")} placeholder={t("members.form.slack_example")} value={values.slackName}
              onValueChange={({ value }) => set("slackName", value)} inputProps={{ maxLength: 30 }} />
          </div>
        ) : null}
        <CodeAccountPicker kind="github" value={values.githubLogin} onChange={(v) => set("githubLogin", v)} hints={hints} />
        <CodeAccountPicker kind="gitlab" value={values.gitlabAccount} onChange={(v) => set("gitlabAccount", v)} hints={hints} />
        <CodeAccountPicker kind="bitbucket" value={values.bitbucketAccount} onChange={(v) => set("bitbucketAccount", v)} hints={hints} />
        <TextField label={t("members.form.jira")} description={t("members.form.jira_hint")} value={values.jiraAccount}
          onValueChange={({ value }) => set("jiraAccount", value)} inputProps={{ maxLength: 254, autoCapitalize: "none", spellCheck: false }} />
        <TextField label={t("members.form.calendar")} description={t("members.form.calendar_hint")} value={values.calendarEmail}
          onValueChange={({ value }) => set("calendarEmail", value)} inputProps={{ type: "email", maxLength: 254, autoCapitalize: "none", spellCheck: false }} />
        {askPrinciples ? (
          <Checkbox checked={ack} onCheckedChange={(v) => setAck(v === true)} label={t("members.form.ack")} />
        ) : null}
        <SaveError message={error} />
      </form>
    </Sheet>
  );
}

/** 이메일 앞부분(@ 앞). 이메일이 아니면 "". */
function emailLocal(email: string): string {
  const at = email.indexOf("@");
  return at > 0 ? email.slice(0, at) : "";
}

/**
 * 폼을 열면 첫 칸(이름)에 포커스 — 키트 Sheet 는 열 때 대화상자 자체에 포커스를 둬서 Tab 두 번(닫기 → 이름)이 필요했다.
 * 대화상자가 제 포커스를 잡는 때가 열린 뒤 몇 프레임 안이라, 그동안 포커스가 폼 칸 밖(대화상자·body)에 있으면 이름 칸으로 옮긴다.
 * 사용자가 먼저 누르거나 고르면(키·포인터) 바로 멈춘다. 셸(Shadow DOM)이면 그 루트의 activeElement 로 본다.
 */
function useFirstFocus(formRef: RefObject<HTMLFormElement | null>) {
  useEffect(() => {
    let frames = 0;
    let raf = 0;
    let stopped = false;
    const stop = () => { stopped = true; };
    window.addEventListener("keydown", stop, true);
    window.addEventListener("pointerdown", stop, true);
    const tick = () => {
      if (stopped) { return; }
      const input = formRef.current?.querySelector<HTMLInputElement>("input");
      if (input) {
        const root = input.getRootNode() as Document | ShadowRoot;
        const active = root.activeElement;
        if (!active || !formRef.current?.contains(active)) { input.focus({ preventScroll: true }); }
      }
      if (++frames < 10) { raf = requestAnimationFrame(tick); }
    };
    raf = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("keydown", stop, true);
      window.removeEventListener("pointerdown", stop, true);
    };
  }, [formRef]);
}
