import { describe, expect, it } from "vitest";
import { execFileSync } from "node:child_process";

function configuredApiUrl(value) {
  const env = { ...process.env };
  if (value === undefined) {
    delete env.NEXT_PUBLIC_API_URL;
  } else {
    env.NEXT_PUBLIC_API_URL = value;
  }

  return execFileSync(
    process.execPath,
    ["-e", "process.stdout.write(require('./next.config.js').env.NEXT_PUBLIC_API_URL)"],
    { cwd: process.cwd(), env, encoding: "utf8" },
  );
}

describe("storefront Go API configuration", () => {
  it("defaults to the local Go API", () => {
    expect(configuredApiUrl(undefined)).toBe("http://localhost:5000");
  });

  it("normalizes the deployed Go API origin", () => {
    expect(configuredApiUrl("https://go-api.onrender.com/api/"))
      .toBe("https://go-api.onrender.com");
  });
});
