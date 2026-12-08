import { apiGet, apiPut } from "./client";

/**
 * 맥 알림(v5 ⑦, 서버 /v1/notify/settings). 켜면 맥 수집기가 09:00 이후 하루 한 번
 * 챙길 사람·오늘 1:1·바뀐 약속의 수만 맥 알림으로 띄운다(이름 없음). 기본 꺼짐.
 */
export interface NotifySettings {
  dailySummary: boolean;
}

export const notifyKeys = { settings: ["notify", "settings"] as const };

export function getNotifySettings(): Promise<NotifySettings> {
  return apiGet<NotifySettings>("/notify/settings");
}

export function putNotifySettings(input: NotifySettings): Promise<NotifySettings> {
  return apiPut<NotifySettings>("/notify/settings", input);
}
