import { afterEach, describe, expect, it, vi } from "vitest";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { ApiError, apiGet } from "../client";

afterEach(() => { vi.unstubAllGlobals(); });

describe("ApiError", () => {
  it("keeps the envelope's key and params next to the message", async () => {
    stubApi({
      "GET /members/x": () => new Reply(400, {
        error: { code: "BAD_REQUEST", key: "field.too_long", message: "Name can be at most 60 characters", params: { field: "label.name", max: "60" }, requestId: "t" },
      }),
    });
    const err = await apiGet("/members/x").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    const e = err as ApiError;
    expect([e.status, e.code, e.message, e.key]).toEqual([400, "BAD_REQUEST", "Name can be at most 60 characters", "field.too_long"]);
    expect(e.params).toEqual({ field: "label.name", max: "60" });
  });

  it("works without a key (older server, or a body that is not JSON)", async () => {
    stubApi();
    const e = await apiGet("/nowhere").catch((x: unknown) => x) as ApiError;
    expect([e.code, e.key, e.params]).toEqual(["NOT_FOUND", undefined, undefined]);
    expect(e.message).toContain("/nowhere");
  });
});
