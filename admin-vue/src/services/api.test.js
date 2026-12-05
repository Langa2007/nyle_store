import { afterEach, describe, expect, it, vi } from "vitest";
import { apiRequest, normalizeApiUrl } from "./api.js";

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("Vue admin Go API client", () => {
  it("normalizes a Go API origin with an optional /api suffix", () => {
    expect(normalizeApiUrl("https://go-api.onrender.com/api/"))
      .toBe("https://go-api.onrender.com");
  });

  it("defaults to the deployed Go API and sends credentialed requests", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(
      JSON.stringify({ products: [] }),
      { status: 200, headers: { "Content-Type": "application/json" } },
    ));
    vi.stubGlobal("fetch", fetchMock);

    await apiRequest("/api/products");

    expect(fetchMock.mock.calls[0][0]).toBe("https://nyle-store.onrender.com/api/products");
    expect(fetchMock.mock.calls[0][1].credentials).toBe("include");
  });

  it("allows an explicit localhost API origin for local testing", () => {
    expect(normalizeApiUrl("http://localhost:5000")).toBe("http://localhost:5000");
  });
});
