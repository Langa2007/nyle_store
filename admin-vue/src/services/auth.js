import { ref } from "vue";
import { apiRequest, jsonBody } from "./api.js";

export const admin = ref(null);

async function getClientIp() {
  try {
    const response = await fetch("https://api.ipify.org?format=json");
    if (!response.ok) throw new Error(`IP lookup failed (${response.status})`);
    const data = await response.json();
    return data.ip || "unknown";
  } catch (error) {
    console.warn("Could not determine client IP:", error);
    return "unknown";
  }
}

export async function verifyAdmin() {
  const result = await apiRequest("/api/admin/auth/verify-token");
  if (!result?.valid) throw new Error("Admin session is not valid");
  admin.value = {
    ...(result.admin || {}),
    name: result.admin?.name || localStorage.getItem("adminName") || undefined,
  };
  return admin.value;
}

export async function loginAdmin(email, password) {
  const result = await apiRequest("/api/admin/auth/login", {
    method: "POST",
    body: jsonBody({ email, password }),
  });
  admin.value = result.admin || null;
  localStorage.setItem("adminLoggedIn", "true");
  localStorage.setItem("adminLastActive", Date.now().toString());
  if (result.admin?.name) localStorage.setItem("adminName", result.admin.name);
  localStorage.setItem("adminInitialIp", await getClientIp());
  return result;
}

export async function logoutAdmin() {
  try {
    await apiRequest("/api/admin/auth/logout", { method: "POST" });
  } finally {
    admin.value = null;
    for (const key of [
      "adminLoggedIn",
      "adminLastActive",
      "adminInitialIp",
      "adminTabHidden",
      "adminName",
      "adminAccessToken",
      "adminRefreshToken",
    ]) localStorage.removeItem(key);
  }
}
