<script setup>
import { ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { loginAdmin } from "../services/auth.js";

const route = useRoute();
const router = useRouter();
const email = ref("");
const password = ref("");
const loading = ref(false);
const error = ref("");

const reasonMessages = {
  inactive: "Your admin session expired after 10 minutes of inactivity. Please log in again.",
  session_replaced: "Your session was closed because this admin account logged in from another device.",
  unauthorized: "Your session is no longer valid. Please log in again.",
};
if (typeof route.query.reason === "string") {
  error.value = reasonMessages[route.query.reason] || "";
}

async function submit() {
  loading.value = true;
  error.value = "";
  try {
    await loginAdmin(email.value, password.value);
    localStorage.removeItem("adminSecurityReason");
    await router.replace(typeof route.query.next === "string" ? route.query.next : "/dashboard");
  } catch (requestError) {
    error.value = requestError.message || "Login failed";
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <main class="login-page">
    <section class="login-card">
      <div class="brand-mark login-mark">N</div>
      <span class="eyebrow">Nyle Store</span>
      <h1>Admin sign in</h1>
      <p class="muted">Use your administrator account to continue.</p>
      <form class="stack-form" @submit.prevent="submit">
        <label>Email<input v-model.trim="email" type="email" autocomplete="username" required /></label>
        <label>Password<input v-model="password" type="password" autocomplete="current-password" required /></label>
        <p v-if="error" class="error-message" role="alert">{{ error }}</p>
        <button class="primary-button full-width" type="submit" :disabled="loading">
          {{ loading ? "Signing in…" : "Sign in" }}
        </button>
      </form>
    </section>
  </main>
</template>
