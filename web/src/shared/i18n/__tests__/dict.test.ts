import { describe, expect, it } from "vitest";
import { areas } from "../dict";
import type { Entry } from "../define";

const placeholders = (text: string) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
const forms = (entry: Entry) => (typeof entry === "string" ? [entry] : [entry.one, entry.other]);

describe("화면 문구 사전", () => {
  it.each(Object.entries(areas))("%s: 키는 모두 영역 이름으로 시작하고, en·ko 키가 같다", (area, dict) => {
    const en = Object.keys(dict.en);
    const ko = Object.keys(dict.ko);
    expect(en.filter((k) => !k.startsWith(`${area}.`))).toEqual([]);
    expect([...ko].sort()).toEqual([...en].sort());
  });

  it.each(Object.entries(areas))("%s: 빈 문구가 없고, 같은 키의 en·ko 자리표시자가 같다", (_area, dict) => {
    const en = dict.en as Record<string, Entry>;
    const ko = dict.ko as Record<string, Entry>;
    for (const key of Object.keys(en)) {
      const want = placeholders(forms(en[key])[0]);
      for (const text of [...forms(en[key]), ...forms(ko[key])]) {
        expect(text.trim(), key).not.toBe("");
        expect(placeholders(text), `${key}: ${text}`).toEqual(want);
      }
    }
  });

  it("X5: 슬랙 가져오기 화면은 탭 이름 그대로 'Connections › Slack import' · '연결 › 슬랙 가져오기'로 부른다", () => {
    const texts = Object.values(areas).flatMap((dict) => [...Object.values(dict.en), ...Object.values(dict.ko)].flatMap((e) => forms(e as Entry)));
    expect(texts.filter((x) => /Settings ›|설정 ›|Make a collector token/.test(x))).toEqual([]);
    expect(areas.app.en["app.nav.settings"]).toBe("Connections");
    expect(areas.app.ko["app.nav.settings"]).toBe("연결");
    expect(areas.errors.en["errors.collect.token_invalid"]).toContain("Connections › Slack import");
    expect(areas.errors.ko["errors.collect.token_invalid"]).toContain("연결 › 슬랙 가져오기");
    expect(areas.settings.en["settings.fetch.no_collector"]).toContain("Connections › Slack import");
    expect(areas.settings.ko["settings.calendar.step1"]).toContain("연결 › 슬랙 가져오기 › 수집기 연결 토큰 만들기");
  });

  it("영역끼리 키가 겹치지 않는다", () => {
    const seen = new Map<string, string>();
    for (const [area, dict] of Object.entries(areas)) {
      for (const key of Object.keys(dict.en)) {
        expect(seen.get(key), key).toBeUndefined();
        seen.set(key, area);
      }
    }
  });
});
