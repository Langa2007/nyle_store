<script setup>
import { onMounted, ref } from "vue";
import { apiRequest, jsonBody } from "../services/api.js";

const error = ref("");
const loading = ref(true);
const summary = ref({});
const vendors = ref([]);
const products = ref([]);
const search = ref("");
const users = ref([]);
const message = ref("");

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const [userSummary, pendingVendors, pendingProducts] = await Promise.all([
      apiRequest("/api/admin/users/summary"),
      apiRequest("/api/vendors/pending"),
      apiRequest("/api/admin/products/pending"),
    ]);
    summary.value = userSummary || {};
    vendors.value = Array.isArray(pendingVendors) ? pendingVendors : pendingVendors?.vendors || [];
    products.value = Array.isArray(pendingProducts) ? pendingProducts : pendingProducts?.products || [];
  } catch (requestError) {
    error.value = requestError.message;
  } finally {
    loading.value = false;
  }
}

async function searchUsers() {
  message.value = "";
  error.value = "";
  try {
    const result = await apiRequest(`/api/admin/users/search?q=${encodeURIComponent(search.value)}`);
    users.value = Array.isArray(result) ? result : result?.users || [];
  } catch (requestError) {
    error.value = requestError.message;
  }
}

async function removeUser(user) {
  if (!window.confirm(`Delete user ${user.email || user.id}? This cannot be undone.`)) return;
  try {
    await apiRequest(`/api/admin/users/${encodeURIComponent(user.id)}`, { method: "DELETE" });
    users.value = users.value.filter((item) => item.id !== user.id);
    message.value = "User deleted.";
  } catch (requestError) {
    error.value = requestError.message;
  }
}

async function reviewItem(kind, item, action) {
  const vendor = kind === "vendor";
  const url = vendor
    ? `/api/vendors/${item.id}/${action}`
    : `/api/admin/products/${item.id}/${action}`;
  const method = "PUT";
  try {
    let body;
    if (action === "reject" && !vendor) {
      const reason = window.prompt("Reason for rejection (at least 10 characters):");
      if (reason === null) return;
      body = jsonBody({ reason: reason.trim() || "Rejected by admin" });
    }
    await apiRequest(url, { method, ...(body ? { body } : {}) });
    if (vendor) vendors.value = vendors.value.filter((row) => row.id !== item.id);
    else products.value = products.value.filter((row) => row.id !== item.id);
    const result = action === "approve" ? "approved" : "rejected";
    message.value = `${kind === "vendor" ? "Vendor" : "Product"} ${result}.`;
  } catch (requestError) {
    error.value = requestError.message;
  }
}

onMounted(load);
</script>

<template>
  <section class="page-content">
    <div class="page-heading">
      <div><h2>Overview</h2><p class="muted">Moderation and customer account operations.</p></div>
      <button class="secondary-button" type="button" @click="load">Refresh</button>
    </div>
    <p v-if="error" class="error-message" role="alert">{{ error }}</p>
    <p v-if="message" class="success-message" role="status">{{ message }}</p>
    <div class="stat-grid">
      <article class="stat-card"><span>Customers</span><strong>{{ summary.totalUsers ?? summary.total_users ?? summary.total ?? "—" }}</strong></article>
      <article class="stat-card"><span>Pending vendors</span><strong>{{ vendors.length }}</strong></article>
      <article class="stat-card"><span>Pending products</span><strong>{{ products.length }}</strong></article>
    </div>
    <p v-if="loading" class="empty-state">Loading dashboard…</p>
    <div v-else class="dashboard-columns">
      <section class="panel">
        <div class="panel-heading"><h3>Pending vendors</h3><router-link to="/dashboard/vendors">Manage vendors</router-link></div>
        <div v-if="vendors.length" class="compact-list">
          <article v-for="vendor in vendors.slice(0, 5)" :key="vendor.id" class="compact-row">
            <div><strong>{{ vendor.company_name || vendor.name || vendor.email }}</strong><small>{{ vendor.email || vendor.status }}</small></div>
            <div class="row-actions">
              <button class="small-button success-button" @click="reviewItem('vendor', vendor, 'approve')">Approve</button>
              <button class="small-button danger-button" @click="reviewItem('vendor', vendor, 'reject')">Reject</button>
            </div>
          </article>
        </div>
        <p v-else class="muted">No pending vendors.</p>
      </section>
      <section class="panel">
        <div class="panel-heading"><h3>Pending products</h3><router-link to="/dashboard/products">Manage products</router-link></div>
        <div v-if="products.length" class="compact-list">
          <article v-for="product in products.slice(0, 5)" :key="product.id" class="compact-row">
            <div><strong>{{ product.name }}</strong><small>{{ product.vendor_name || product.status }}</small></div>
            <div class="row-actions">
              <button class="small-button success-button" @click="reviewItem('product', product, 'approve')">Approve</button>
              <button class="small-button danger-button" @click="reviewItem('product', product, 'reject')">Reject</button>
            </div>
          </article>
        </div>
        <p v-else class="muted">No pending products.</p>
      </section>
    </div>
    <section class="panel user-search-panel">
      <div class="panel-heading"><div><h3>GDPR lookup and deletion</h3><p class="muted">Search for a customer record and request account deletion.</p></div></div>
      <form class="inline-form" @submit.prevent="searchUsers">
        <input v-model.trim="search" aria-label="Search users" placeholder="Search by name or email (4+ characters)" minlength="4" required />
        <button class="primary-button" type="submit" :disabled="search.trim().length < 4">Search users</button>
      </form>
      <div v-if="users.length" class="table-wrap">
        <table><thead><tr><th>User</th><th>Email</th><th>Actions</th></tr></thead>
          <tbody><tr v-for="user in users" :key="user.id"><td>{{ user.name || user.full_name || user.id }}</td><td>{{ user.email }}</td><td><button class="small-button danger-button" @click="removeUser(user)">Delete</button></td></tr></tbody>
        </table>
      </div>
    </section>
  </section>
</template>
