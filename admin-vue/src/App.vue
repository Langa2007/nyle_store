<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { admin, logoutAdmin, verifyAdmin } from "./services/auth.js";
import { apiRequest } from "./services/api.js";

const route = useRoute();
const router = useRouter();
const isLogin = computed(() => route.path === "/login");
const notifications = ref({});
const navItems = [
  { label: "Dashboard", path: "/dashboard", icon: "⌂" },
  { label: "Vendors", path: "/dashboard/vendors", icon: "♙" },
  { label: "Products", path: "/dashboard/products", icon: "▣" },
  { label: "Deals", path: "/dashboard/products/all", icon: "✦" },
  { label: "Orders", path: "/dashboard/orders", icon: "▤" },
  { label: "Categories", path: "/dashboard/categories", icon: "▦" },
  { label: "Hero slides", path: "/dashboard/hero", icon: "▧" },
  { label: "Vendor leads", path: "/dashboard/leads", icon: "♧" },
  { label: "Newsletter", path: "/dashboard/newsletter", icon: "✉" },
  { label: "Partners", path: "/dashboard/partners", icon: "♧" },
  { label: "Reports", path: "/dashboard/reports", icon: "⚑" },
  { label: "Reviews", path: "/dashboard/reviews", icon: "☆" },
  { label: "Settings", path: "/dashboard/settings", icon: "⚙" },
];
const notificationKeys = {
  Vendors: "pendingVendors",
  Partners: "pendingPartners",
  Orders: "pendingOrders",
  Reports: "openReportedIssues",
  Reviews: "pendingReviews",
};
const INACTIVITY_LIMIT = 10 * 60 * 1000;
const VERIFY_INTERVAL = 60 * 1000;
let inactivityTimer;
let verifyTimer;
let notificationsTimer;
let ipCheckTimer;
let hiddenAt = null;
let redirecting = false;

function isActive(path) {
  return route.path === path;
}

function badgeFor(label) {
  const key = notificationKeys[label];
  const count = key ? Number(notifications.value[key] || 0) : 0;
  return count > 0 ? count : null;
}

async function loadNotifications() {
  try {
    const result = await apiRequest("/api/admin/notifications/summary");
    notifications.value = result?.details || {};
  } catch (error) {
    console.error("Could not load admin notification summary:", error);
  }
}

async function logout() {
  try {
    await logoutAdmin();
  } catch (error) {
    console.error("Admin logout failed:", error);
  } finally {
    localStorage.setItem("adminLogoutEvent", Date.now().toString());
    router.replace("/login");
  }
}

function clearTimers() {
  window.clearTimeout(inactivityTimer);
  window.clearInterval(verifyTimer);
  window.clearInterval(ipCheckTimer);
}

function forceLogout(reason) {
  if (redirecting) return;
  redirecting = true;
  clearTimers();
  localStorage.setItem("adminSecurityReason", reason);
  localStorage.setItem("adminLogoutEvent", Date.now().toString());
  void logoutAdmin().catch((error) => console.error("Admin logout failed:", error));
  router.replace({ path: "/login", query: { reason } });
}

function checkActivity() {
  const lastActive = Number(localStorage.getItem("adminLastActive") || Date.now());
  if (Date.now() - lastActive >= INACTIVITY_LIMIT) {
    forceLogout("inactive");
    return false;
  }
  return true;
}

function resetInactivityTimer() {
  window.clearTimeout(inactivityTimer);
  localStorage.setItem("adminLastActive", Date.now().toString());
  inactivityTimer = window.setTimeout(() => forceLogout("inactive"), INACTIVITY_LIMIT);
}

async function verifySession() {
  if (isLogin.value) return;
  if (!checkActivity()) return;
  try {
    await verifyAdmin();
  } catch (error) {
    const reason = /session replaced|newer login/i.test(error.message) ? "session_replaced" : "unauthorized";
    forceLogout(reason);
  }
}

async function checkIpChange() {
  const initialIp = localStorage.getItem("adminInitialIp");
  if (!initialIp || initialIp === "unknown") return;
  try {
    const response = await fetch("https://api.ipify.org?format=json");
    if (!response.ok) throw new Error(`IP lookup failed (${response.status})`);
    const result = await response.json();
    if (result.ip && result.ip !== initialIp) forceLogout("unauthorized");
  } catch (error) {
    console.warn("Could not verify client IP:", error);
  }
}

function handleActivity() {
  if (!isLogin.value) resetInactivityTimer();
}

function handleVisibilityChange() {
  if (document.visibilityState === "hidden") {
    hiddenAt = Date.now();
    localStorage.setItem("adminTabHidden", String(hiddenAt));
    return;
  }
  const storedHiddenAt = Number(localStorage.getItem("adminTabHidden") || hiddenAt || 0);
  hiddenAt = null;
  localStorage.removeItem("adminTabHidden");
  if (storedHiddenAt && Date.now() - storedHiddenAt >= INACTIVITY_LIMIT) {
    forceLogout("inactive");
    return;
  }
  if (checkActivity()) {
    resetInactivityTimer();
    void verifySession();
  }
}

function handleStorage(event) {
  if (event.key === "adminLogoutEvent" && !isLogin.value) forceLogout("unauthorized");
}

function handleExpired() {
  if (!isLogin.value) forceLogout("unauthorized");
}

watch([isLogin, admin], ([loginPage, currentAdmin]) => {
  clearTimers();
  window.clearInterval(notificationsTimer);
  if (loginPage) {
    if (currentAdmin) redirecting = false;
    return;
  }
  if (!currentAdmin) return;
  resetInactivityTimer();
  verifyTimer = window.setInterval(verifySession, VERIFY_INTERVAL);
  ipCheckTimer = window.setInterval(checkIpChange, 2 * 60 * 1000);
  void loadNotifications();
  notificationsTimer = window.setInterval(loadNotifications, VERIFY_INTERVAL);
}, { immediate: true });

onMounted(() => {
  window.addEventListener("admin:auth-expired", handleExpired);
  window.addEventListener("storage", handleStorage);
  document.addEventListener("visibilitychange", handleVisibilityChange);
  window.addEventListener("focus", verifySession);
  for (const event of ["mousedown", "mousemove", "keydown", "scroll", "touchstart", "click"]) {
    window.addEventListener(event, handleActivity, { passive: true });
  }
});

onUnmounted(() => {
  clearTimers();
  window.clearInterval(notificationsTimer);
  window.removeEventListener("admin:auth-expired", handleExpired);
  window.removeEventListener("storage", handleStorage);
  document.removeEventListener("visibilitychange", handleVisibilityChange);
  window.removeEventListener("focus", verifySession);
  for (const event of ["mousedown", "mousemove", "keydown", "scroll", "touchstart", "click"]) {
    window.removeEventListener(event, handleActivity);
  }
});
</script>

<template>
  <router-view v-if="isLogin" />
  <div v-else class="app-shell">
    <aside class="sidebar">
      <div class="brand">
        <div class="brand-mark">N</div>
        <div><strong>Nyle Store</strong><small>Administration</small></div>
      </div>
      <nav class="nav-list" aria-label="Admin navigation">
        <router-link
          v-for="item in navItems"
          :key="item.path"
          :to="item.path"
          class="nav-link"
          :class="{ active: isActive(item.path) }"
        >
          <span class="nav-icon" aria-hidden="true">{{ item.icon }}</span>
          <span>{{ item.label }}</span>
          <span v-if="badgeFor(item.label)" class="nav-badge">{{ badgeFor(item.label) }}</span>
        </router-link>
      </nav>
      <button class="logout-button" type="button" @click="logout">Sign out</button>
    </aside>
    <main class="main-area">
      <header class="topbar">
        <div>
          <span class="eyebrow">Admin workspace</span>
          <h1>{{ route.meta.title || "Nyle Store" }}</h1>
        </div>
        <div class="admin-chip">
          <span class="avatar">{{ (admin?.name || admin?.email || "A").slice(0, 1).toUpperCase() }}</span>
          <span>{{ admin?.name || admin?.email || "Administrator" }}</span>
        </div>
      </header>
      <router-view />
    </main>
  </div>
</template>
