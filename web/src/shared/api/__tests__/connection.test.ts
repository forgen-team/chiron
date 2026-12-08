import { afterEach, describe, expect, it, vi } from "vitest";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { ApiError, ServerUnreachableError, apiGet, errorMessage } from "../client";
import { connectionState } from "../connection";

afterEach(() => { vi.unstubAllGlobals(); });

describe("서버에 못 닿음 vs 서버 오류", () => {
  it("fetch 자체가 실패하면(서버 꺼짐) ServerUnreachableError 로 알리고 끊김으로 기록한다", async () => {
    stubApi({ "GET /members": () => ({ members: [] }) });
    await apiGet("/members");
    const okAt = connectionState().lastOkAt;
    expect(okAt).not.toBeNull();

    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("Failed to fetch"); }));
    const err = await apiGet("/members").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ServerUnreachableError);
    expect(connectionState()).toEqual({ offline: true, lastOkAt: okAt });
    expect(errorMessage(err)).toBe("chiron 서버에 연결할 수 없어요 — 서버가 꺼졌거나 다시 시작 중일 수 있어요.");
  });

  it("서버가 500 으로 답하면 ApiError 이고 끊김이 아니다", async () => {
    stubApi({ "GET /members": () => new Reply(500, { error: { code: "INTERNAL", message: "boom", requestId: "t" } }) });
    const err = await apiGet("/members").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(500);
    expect(connectionState().offline).toBe(false);
  });

  it("게이트웨이가 chiron 대신 답한 502(오류 봉투 없음)는 못 닿음, chiron 봉투가 있는 502 는 서버 오류", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("Bad Gateway", { status: 502 })));
    expect(await apiGet("/members").catch((e: unknown) => e)).toBeInstanceOf(ServerUnreachableError);
    expect(connectionState().offline).toBe(true);

    stubApi({ "GET /members": () => new Reply(502, { error: { code: "UPSTREAM", key: "errors.upstream", message: "x", requestId: "t" } }) });
    expect(await apiGet("/members").catch((e: unknown) => e)).toBeInstanceOf(ApiError);
    expect(connectionState().offline).toBe(false);
  });

  it("호출한 쪽이 끊은 요청(abort)은 끊김이 아니다", async () => {
    const controller = new AbortController();
    controller.abort();
    vi.stubGlobal("fetch", vi.fn(async () => { throw new DOMException("aborted", "AbortError"); }));
    const err = await apiGet("/members", { signal: controller.signal }).catch((e: unknown) => e);
    expect(err).not.toBeInstanceOf(ServerUnreachableError);
    expect(connectionState().offline).toBe(false);
  });
});
