export function normalizeApiUrl(value = import.meta.env.VITE_API_URL) {
  const configuredApiUrl = (value || "https://nyle-store.onrender.com").replace(/\/+$/, "");
  return configuredApiUrl.endsWith("/api")
    ? configuredApiUrl.slice(0, -4)
    : configuredApiUrl;
}

const API_URL = normalizeApiUrl();

async function send(path, options = {}) {
  const headers = new Headers(options.headers || {});
  const hasBody = options.body !== undefined && options.body !== null;
  const isFormData = typeof FormData !== "undefined" && options.body instanceof FormData;

  if (hasBody && !isFormData && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  return fetch(`${API_URL}${path}`, {
    ...options,
    headers,
    credentials: "include",
  });
}

async function parseResponse(response) {
  const contentType = response.headers.get("content-type") || "";
  const body = contentType.includes("application/json")
    ? await response.json()
    : await response.text();

  if (!response.ok) {
    const message = typeof body === "string"
      ? body || `Request failed (${response.status})`
      : body?.error || body?.message || `Request failed (${response.status})`;
    throw new Error(message);
  }

  return body;
}

export async function apiRequest(path, options = {}) {
  let response = await send(path, options);

  if (
    response.status === 401 &&
    path !== "/api/admin/auth/login" &&
    path !== "/api/admin/auth/verify-token" &&
    path !== "/api/admin/auth/refresh" &&
    path !== "/api/admin/auth/logout"
  ) {
    const refresh = await send("/api/admin/auth/refresh", { method: "POST" });
    if (refresh.ok) {
      response = await send(path, options);
    } else {
      window.dispatchEvent(new Event("admin:auth-expired"));
    }
  }

  return parseResponse(response);
}

export const jsonBody = (value) => JSON.stringify(value);
