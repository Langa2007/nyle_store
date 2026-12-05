<script setup>
import { computed, onMounted, reactive, ref, watch } from "vue";
import { apiRequest, jsonBody } from "../services/api.js";

const props = defineProps({
  title: { type: String, required: true },
  feature: { type: String, required: true },
});

const records = ref([]);
const loading = ref(false);
const saving = ref(false);
const error = ref("");
const notice = ref("");
const editing = ref(null);
const selectedImage = ref(null);
const search = ref("");
const statusFilter = ref("all");
const resolutionMessages = reactive({});
const statusDrafts = reactive({});
const selectedVendorIds = ref([]);
const detailRecord = ref(null);
const detailLoading = ref(false);
const sortBy = ref("newest");
const form = reactive({});

const fields = computed(() => {
  if (props.feature === "categories") return [{ key: "name", label: "Category name", required: true }];
  if (props.feature === "hero") return [
    { key: "title", label: "Title" },
    { key: "subtitle", label: "Subtitle" },
    { key: "button_text", label: "Button text" },
    { key: "button_link", label: "Button link" },
    { key: "order_index", label: "Display order", type: "number" },
    { key: "image_url", label: "Image URL", type: "url" },
  ];
  if (props.feature === "newsletter") return [
    { key: "title", label: "Subject", required: true },
    { key: "message", label: "Message", type: "textarea", required: true },
  ];
  return [];
});

const statusOptions = computed(() => ({
  vendors: ["pending", "approved", "rejected", "active"],
  orders: ["pending", "processing", "shipped", "delivered", "cancelled"],
  leads: ["pending", "contacted", "link_sent", "rejected"],
  partners: ["pending", "approved", "rejected", "termination_notice", "terminated"],
  reports: ["open", "resolved"],
  reviews: ["pending", "approved", "rejected"],
}[props.feature] || []));

const searchableRecords = computed(() => {
  const term = search.value.trim().toLowerCase();
  const filtered = records.value.filter((record) => {
    const matchesText = !term || Object.values(record).some((value) =>
      String(value ?? "").toLowerCase().includes(term),
    );
    const matchesStatus = statusFilter.value === "all" || statusOptions.value.length === 0 ||
      String(record.status || "open").toLowerCase() === statusFilter.value;
    return matchesText && matchesStatus;
  });
  if (props.feature === "vendors") {
    filtered.sort((a, b) => {
      if (sortBy.value === "name") return displayName(a).localeCompare(displayName(b));
      const dateA = new Date(a.created_at || 0).getTime();
      const dateB = new Date(b.created_at || 0).getTime();
      return sortBy.value === "oldest" ? dateA - dateB : dateB - dateA;
    });
  }
  return filtered;
});
const visibleVendorIds = computed(() => searchableRecords.value.map(recordId));
const allVisibleVendorsSelected = computed(() =>
  visibleVendorIds.value.length > 0 &&
  visibleVendorIds.value.every((id) => selectedVendorIds.value.includes(String(id))),
);
const selectedPendingVendors = computed(() => records.value.filter((record) =>
  selectedVendorIds.value.includes(String(recordId(record))) &&
  String(record.status).toLowerCase() === "pending",
));
const summaryStats = computed(() => {
  if (props.feature === "categories") return [
    { label: "Categories", value: records.value.length },
    { label: "Products assigned", value: records.value.reduce((sum, record) => sum + Number(record.product_count || 0), 0) },
    { label: "Categories in use", value: records.value.filter((record) => Number(record.product_count || 0) > 0).length },
  ];
  if (props.feature === "vendors") return [
    { label: "Total vendors", value: records.value.length },
    { label: "Pending review", value: records.value.filter((record) => record.status === "pending").length },
    { label: "Approved / active", value: records.value.filter((record) => ["approved", "active"].includes(record.status)).length },
  ];
  if (props.feature === "partners") return [
    { label: "Applications", value: records.value.length },
    { label: "Pending review", value: records.value.filter((record) => record.status === "pending").length },
    { label: "Approved", value: records.value.filter((record) => record.status === "approved").length },
  ];
  return [];
});

function extractRows(data) {
  if (Array.isArray(data)) return data;
  for (const key of ["items", "leads", "categories", "vendors", "orders", "slides", "subscribers", "reviews", "data"]) {
    if (Array.isArray(data?.[key])) return data[key];
  }
  return [];
}

function recordId(record) {
  return record.id ?? record.order_id ?? record._id;
}

async function load() {
  loading.value = true;
  error.value = "";
  notice.value = "";
  selectedVendorIds.value = [];
  try {
    const paths = {
      categories: "/api/admin/categories",
      vendors: "/api/admin/vendors",
      orders: "/api/admin/orders",
      hero: "/api/admin/hero-slides",
      leads: "/api/vendor-leads",
      newsletter: "/api/newsletter/subscribers",
      partners: "/api/partners/applications",
      reports: "/api/reports",
      reviews: "/api/reviews/admin/list",
    };
    if (props.feature === "settings") {
      records.value = [];
      return;
    }
    const data = await apiRequest(paths[props.feature]);
    records.value = props.feature === "partners" ? (data?.data || []) : extractRows(data);
    if (!Array.isArray(records.value)) records.value = [];
    for (const record of records.value) {
      const id = recordId(record);
      if (id !== undefined && record.status) statusDrafts[id] = record.status;
    }
  } catch (requestError) {
    error.value = requestError.message;
  } finally {
    loading.value = false;
  }
}

function resetForm() {
  for (const key of Object.keys(form)) delete form[key];
  for (const field of fields.value) form[field.key] = "";
  editing.value = null;
  selectedImage.value = null;
}

function editRecord(record) {
  editing.value = recordId(record);
  for (const field of fields.value) form[field.key] = record[field.key] ?? "";
  selectedImage.value = null;
  window.scrollTo({ top: 0, behavior: "smooth" });
}

async function submitForm() {
  error.value = "";
  notice.value = "";
  saving.value = true;
  try {
    if (props.feature === "newsletter") {
      const result = await apiRequest("/api/newsletter/send", {
        method: "POST",
        body: jsonBody({ title: form.title, message: form.message }),
      });
      notice.value = result?.message || "Newsletter sent.";
      resetForm();
      return;
    }

    const body = new FormData();
    for (const [key, value] of Object.entries(form)) {
      if (value !== "" && value !== null && value !== undefined) body.append(key, value);
    }
    if (selectedImage.value) body.append("image", selectedImage.value);

    const isEdit = editing.value !== null;
    const path = props.feature === "categories"
      ? `/api/admin/categories${isEdit ? `/${encodeURIComponent(editing.value)}` : ""}`
      : `/api/admin/hero-slides${isEdit ? `/${encodeURIComponent(editing.value)}` : ""}`;
    await apiRequest(path, { method: isEdit ? "PUT" : "POST", body });
    notice.value = `${props.feature === "hero" ? "Slide" : "Category"} ${isEdit ? "updated" : "created"}.`;
    resetForm();
    await load();
    notice.value = `${props.feature === "hero" ? "Slide" : "Category"} ${isEdit ? "updated" : "created"}.`;
  } catch (requestError) {
    error.value = requestError.message;
  } finally {
    saving.value = false;
  }
}

async function removeRecord(record) {
  if (!window.confirm(`Delete ${displayName(record)}? This cannot be undone.`)) return;
  const id = recordId(record);
  const path = props.feature === "categories"
    ? `/api/admin/categories/${encodeURIComponent(id)}`
    : props.feature === "hero"
      ? `/api/admin/hero-slides/${encodeURIComponent(id)}`
      : `/api/admin/vendors/${encodeURIComponent(id)}`;
  try {
    await apiRequest(path, { method: "DELETE" });
    records.value = records.value.filter((item) => recordId(item) !== id);
    notice.value = "Record deleted.";
  } catch (requestError) {
    error.value = requestError.message;
  }
}

function displayName(record) {
  return record.company_name || record.legal_name || record.name || record.title || record.full_name ||
    record.organization_name || record.email || `#${recordId(record)}`;
}

function csvCell(value) {
  const rawText = String(value ?? "");
  const text = /^[\t\r\n ]*[=+\-@]/.test(rawText) ? `'${rawText}` : rawText;
  return `"${text.replaceAll('"', '""')}"`;
}

function exportRecords() {
  const columns = props.feature === "categories"
    ? [["id", "ID"], ["name", "Name"], ["product_count", "Product count"], ["image_url", "Image URL"], ["created_at", "Created at"]]
    : [["id", "ID"], ["legal_name", "Legal name"], ["company_name", "Company name"], ["email", "Email"], ["status", "Status"], ["created_at", "Created at"]];
  const csv = [
    columns.map(([, label]) => csvCell(label)).join(","),
    ...searchableRecords.value.map((record) =>
      columns.map(([key]) => csvCell(record[key])).join(","),
    ),
  ].join("\r\n");
  const url = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = `${props.feature}.csv`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 0);
}

function toggleVendorSelection(id) {
  const key = String(id);
  selectedVendorIds.value = selectedVendorIds.value.includes(key)
    ? selectedVendorIds.value.filter((selectedId) => selectedId !== key)
    : [...selectedVendorIds.value, key];
}

function toggleVisibleVendors() {
  const ids = visibleVendorIds.value.map(String);
  selectedVendorIds.value = allVisibleVendorsSelected.value
    ? selectedVendorIds.value.filter((id) => !ids.includes(id))
    : [...new Set([...selectedVendorIds.value, ...ids])];
}

function clearVendorSelection() {
  selectedVendorIds.value = [];
}

async function bulkUpdateVendors(action) {
  const vendors = selectedPendingVendors.value;
  if (!vendors.length) return;
  if (!window.confirm(`${action === "approve" ? "Approve" : "Reject"} ${vendors.length} selected pending vendor(s)?`)) return;
  error.value = "";
  notice.value = "";
  const results = await Promise.allSettled(vendors.map((record) =>
    apiRequest(`/api/admin/vendors/${encodeURIComponent(recordId(record))}/${action}`, { method: "PATCH" }),
  ));
  const failures = results.filter((result) => result.status === "rejected");
  await load();
  if (failures.length) {
    error.value = `${results.length - failures.length} vendor(s) updated; ${failures.length} failed. ${failures[0].reason?.message || "Request failed"}`;
  } else {
    notice.value = `${vendors.length} vendor(s) ${action === "approve" ? "approved" : "rejected"}.`;
  }
}

async function showDetails(record) {
  detailLoading.value = true;
  error.value = "";
  detailRecord.value = record;
  try {
    detailRecord.value = props.feature === "vendors"
      ? await apiRequest(`/api/admin/vendors/details/${encodeURIComponent(recordId(record))}`)
      : record;
  } catch (requestError) {
    error.value = requestError.message;
  } finally {
    detailLoading.value = false;
  }
}

function detailValue(value) {
  if (value === null || value === undefined || value === "") return "—";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

function canUpdatePartnerStatus(record) {
  const status = statusDrafts[recordId(record)] || record.status;
  return !["approved", "rejected", "termination_notice"].includes(status) || Boolean(record.contacted_at);
}

async function runAction(record, action) {
  const id = recordId(record);
  let path;
  let method = "POST";
  let body;

  if (props.feature === "vendors") {
    path = `/api/admin/vendors/${encodeURIComponent(id)}/${action}`;
    method = action === "delete" ? "DELETE" : "PATCH";
  } else if (props.feature === "orders") {
    path = `/api/admin/orders/${encodeURIComponent(id)}/status`;
    method = "PUT";
    body = jsonBody({ status: statusDrafts[id] || record.status });
  } else if (props.feature === "leads") {
    if (action === "send-link") {
      path = `/api/vendor-leads/${encodeURIComponent(id)}/send-link`;
      method = "POST";
    } else {
      path = `/api/vendor-leads/${encodeURIComponent(id)}`;
      method = "PATCH";
      body = jsonBody({ status: statusDrafts[id] || "contacted" });
    }
  } else if (props.feature === "partners") {
    if (action === "contacted") {
      path = `/api/partners/applications/${encodeURIComponent(id)}/contacted`;
      method = "PUT";
    } else {
      path = `/api/partners/applications/${encodeURIComponent(id)}/status`;
      method = "PUT";
      const status = statusDrafts[id] || record.status;
      const terminationReason = status === "termination_notice"
        ? window.prompt("Reason for termination notice:")
        : "";
      if (status === "termination_notice" && !terminationReason?.trim()) return;
      body = jsonBody({ status, ...(terminationReason ? { terminationReason } : {}) });
    }
  } else if (props.feature === "reports") {
    path = `/api/reports/${encodeURIComponent(id)}/resolve`;
    method = "PUT";
    const resolution_message = resolutionMessages[id] || window.prompt("Resolution message:");
    if (!resolution_message?.trim()) return;
    body = jsonBody({ resolution_message });
  } else if (props.feature === "reviews") {
    path = `/api/reviews/admin/${encodeURIComponent(id)}/status`;
    method = "PATCH";
    body = jsonBody({ status: action });
  } else if (props.feature === "hero" && action === "toggle") {
    path = `/api/admin/hero-slides/${encodeURIComponent(id)}`;
    method = "PUT";
    body = jsonBody({ is_active: !record.is_active });
  }

  if (!path) return;
  if (props.feature === "vendors" && action === "delete" &&
      !window.confirm(`Delete ${displayName(record)}? This cannot be undone.`)) return;
  error.value = "";
  notice.value = "";
  try {
    await apiRequest(path, { method, ...(body ? { body } : {}) });
    await load();
    notice.value = "Changes saved.";
  } catch (requestError) {
    error.value = requestError.message;
  }
}

function imageChanged(event) {
  selectedImage.value = event.target.files?.[0] || null;
}

onMounted(() => {
  resetForm();
  load();
});
watch(() => props.feature, () => {
  resetForm();
  search.value = "";
  statusFilter.value = "all";
  load();
});
</script>

<template>
  <section class="page-content">
    <div class="page-heading">
      <div>
        <h2>{{ title }}</h2>
        <p class="muted">{{ feature === "settings" ? "Dashboard preferences and session status." : "Manage records connected to the Nyle Store backend." }}</p>
      </div>
      <button v-if="feature !== 'settings'" class="secondary-button" type="button" @click="load">Refresh</button>
    </div>
    <p v-if="error" class="error-message" role="alert">{{ error }}</p>
    <p v-if="notice" class="success-message" role="status">{{ notice }}</p>

    <div v-if="summaryStats.length" class="stat-grid">
      <article v-for="stat in summaryStats" :key="stat.label" class="stat-card">
        <span>{{ stat.label }}</span><strong>{{ stat.value }}</strong>
      </article>
    </div>

    <template v-if="feature === 'settings'">
      <section class="panel">
        <h3>Session security</h3>
        <p class="muted">Admin access is verified with the backend using HttpOnly session cookies. No access tokens are stored in browser storage.</p>
        <router-link class="text-link" to="/dashboard">Return to dashboard</router-link>
      </section>
    </template>

    <template v-else-if="fields.length">
      <form class="panel stack-form feature-form" @submit.prevent="submitForm">
        <div class="panel-heading"><h3>{{ feature === "newsletter" ? "Create newsletter" : editing === null ? `Add ${feature === "hero" ? "slide" : "category"}` : "Edit record" }}</h3></div>
        <div class="form-grid">
          <label v-for="field in fields" :key="field.key">
            {{ field.label }}
            <textarea v-if="field.type === 'textarea'" v-model="form[field.key]" :required="field.required" rows="5" />
            <input v-else v-model="form[field.key]" :type="field.type || 'text'" :required="field.required" />
          </label>
          <label v-if="feature !== 'newsletter'">
            {{ feature === "hero" ? "Upload image" : "Category image" }}
            <input type="file" accept="image/*" @change="imageChanged" />
          </label>
        </div>
        <p v-if="feature === 'hero'" class="muted">Provide an image URL or upload an image. An image is required when creating a slide.</p>
        <div class="row-actions">
          <button class="primary-button" type="submit" :disabled="saving">{{ saving ? "Saving…" : feature === "newsletter" ? "Send newsletter" : editing === null ? "Create" : "Save changes" }}</button>
          <button v-if="editing !== null" class="secondary-button" type="button" @click="resetForm">Cancel edit</button>
        </div>
      </form>
    </template>

    <section v-if="feature !== 'settings'" class="panel">
      <div class="panel-heading">
        <div><h3>{{ feature === "newsletter" ? "Subscribers" : "Records" }}</h3><span class="muted">{{ searchableRecords.length }} shown</span></div>
        <div class="toolbar">
          <input v-model="search" aria-label="Filter records" placeholder="Filter records" />
          <select v-if="statusOptions.length" v-model="statusFilter" aria-label="Filter by status">
            <option value="all">All statuses</option>
            <option v-for="status in statusOptions" :key="status" :value="status">{{ status.replaceAll("_", " ") }}</option>
          </select>
          <select v-if="feature === 'vendors'" v-model="sortBy" aria-label="Sort vendors">
            <option value="newest">Newest first</option>
            <option value="oldest">Oldest first</option>
            <option value="name">Name A–Z</option>
          </select>
          <button v-if="['categories','vendors'].includes(feature)" class="secondary-button" type="button" @click="exportRecords">Export CSV</button>
        </div>
      </div>
      <div v-if="feature === 'vendors' && selectedVendorIds.length" class="bulk-actions">
        <span>{{ selectedVendorIds.length }} selected ({{ selectedPendingVendors.length }} pending)</span>
        <button class="small-button success-button" type="button" :disabled="!selectedPendingVendors.length" @click="bulkUpdateVendors('approve')">Approve selected</button>
        <button class="small-button danger-button" type="button" :disabled="!selectedPendingVendors.length" @click="bulkUpdateVendors('reject')">Reject selected</button>
        <button class="small-button" type="button" @click="clearVendorSelection">Clear</button>
      </div>
      <p v-if="loading" class="empty-state">Loading records…</p>
      <div v-else-if="!searchableRecords.length" class="empty-state">No records found.</div>
      <div v-else class="table-wrap">
        <table>
          <thead><tr><th v-if="feature === 'vendors'"><input type="checkbox" aria-label="Select visible vendors" :checked="allVisibleVendorsSelected" @change="toggleVisibleVendors" /></th><th>Record</th><th>Details</th><th>Status</th><th>Actions</th></tr></thead>
          <tbody>
            <tr v-for="record in searchableRecords" :key="recordId(record)">
              <td v-if="feature === 'vendors'"><input type="checkbox" :aria-label="`Select ${displayName(record)}`" :checked="selectedVendorIds.includes(String(recordId(record)))" @change="toggleVendorSelection(recordId(record))" /></td>
              <td><strong>{{ displayName(record) }}</strong><small v-if="record.email">{{ record.email }}</small><small v-else>#{{ recordId(record) }}</small></td>
              <td class="record-details">
                <template v-if="feature === 'orders'">
                  {{ record.user_name || record.user_email || "Customer" }} · {{ record.total_amount ?? "—" }}
                </template>
                <template v-else-if="feature === 'reports'">
                  <span>{{ record.description || record.message || "—" }}</span>
                  <input v-model="resolutionMessages[recordId(record)]" placeholder="Resolution message" />
                </template>
                <template v-else-if="feature === 'reviews'">
                  <span>{{ record.general_thoughts || record.feedback_changes || "—" }}</span>
                  <span class="rating">{{ record.display_rating || record.rating ? `${record.display_rating || record.rating} / 5` : "" }}</span>
                </template>
                <template v-else-if="feature === 'partners'">
                  {{ record.country || record.city || record.organization_name || "Application" }}
                </template>
                <template v-else-if="feature === 'leads'">
                  {{ record.business_name || record.phone || record.location || "Lead" }}
                </template>
                <template v-else-if="feature === 'hero'">
                  {{ record.subtitle || record.button_text || record.image_url || "Slide" }}
                </template>
                <template v-else-if="feature === 'categories'">
                  <img v-if="record.image_url" class="category-thumbnail" :src="record.image_url" :alt="`${record.name} category`" loading="lazy" />
                  {{ record.product_count ?? 0 }} products
                </template>
                <template v-else-if="feature === 'newsletter'">
                  {{ record.subscribed_at ? new Date(record.subscribed_at).toLocaleDateString() : "Subscriber" }}
                </template>
                <template v-else>
                  {{ record.legal_name || record.created_at || record.description || "—" }}
                </template>
              </td>
              <td>
                <span v-if="['orders','leads','partners'].includes(feature)">
                  <select v-model="statusDrafts[recordId(record)]" aria-label="Set status">
                    <option v-for="status in statusOptions" :key="status" :value="status">{{ status.replaceAll("_", " ") }}</option>
                  </select>
                </span>
                <span v-else class="status-pill">{{ record.status || (feature === "hero" ? record.is_active ? "active" : "inactive" : "—") }}</span>
              </td>
              <td>
                <div class="row-actions">
                  <template v-if="feature === 'categories' || feature === 'hero'">
                    <button class="small-button" @click="editRecord(record)">Edit</button>
                    <button v-if="feature === 'hero'" class="small-button" @click="runAction(record, 'toggle')">Toggle active</button>
                    <button class="small-button danger-button" @click="removeRecord(record)">Delete</button>
                  </template>
                  <template v-else-if="feature === 'vendors'">
                    <button v-if="record.status === 'pending'" class="small-button success-button" @click="runAction(record, 'approve')">Approve</button>
                    <button v-if="record.status === 'pending'" class="small-button danger-button" @click="runAction(record, 'reject')">Reject</button>
                    <button class="small-button danger-button" @click="runAction(record, 'delete')">Delete</button>
                  </template>
                  <template v-else-if="feature === 'orders'">
                    <button class="small-button" @click="runAction(record, 'status')">Update status</button>
                  </template>
                  <template v-else-if="feature === 'leads'">
                    <button class="small-button" @click="runAction(record, 'contacted')">Update status</button>
                    <button class="small-button" :disabled="record.status !== 'contacted'" @click="runAction(record, 'send-link')">Send signup link</button>
                  </template>
                  <template v-else-if="feature === 'partners'">
                    <button v-if="!record.contacted_at" class="small-button" @click="runAction(record, 'contacted')">Mark contacted</button>
                    <button class="small-button" :disabled="!canUpdatePartnerStatus(record)" :title="canUpdatePartnerStatus(record) ? '' : 'Mark as contacted first'" @click="runAction(record, 'status')">Update status</button>
                  </template>
                  <template v-else-if="feature === 'reports'">
                    <button v-if="record.status !== 'resolved'" class="small-button success-button" @click="runAction(record, 'resolve')">Resolve</button>
                  </template>
                  <template v-else-if="feature === 'reviews'">
                    <button v-if="record.status !== 'approved'" class="small-button success-button" @click="runAction(record, 'approved')">Approve</button>
                    <button v-if="record.status !== 'rejected'" class="small-button danger-button" @click="runAction(record, 'rejected')">Reject</button>
                  </template>
                  <span v-else-if="feature === 'newsletter'" class="muted">—</span>
                  <button v-if="['vendors','partners','reviews','reports','leads'].includes(feature)" class="small-button" type="button" @click="showDetails(record)">Details</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="detailRecord" class="details-backdrop" @click.self="detailRecord = null">
      <section class="details-panel" role="dialog" aria-modal="true" aria-label="Record details">
        <div class="panel-heading">
          <div><h3>{{ displayName(detailRecord) }}</h3><span class="muted">Complete record details</span></div>
          <button class="secondary-button" type="button" @click="detailRecord = null">Close</button>
        </div>
        <p v-if="detailLoading" class="empty-state">Loading details…</p>
        <dl v-else class="detail-list">
          <template v-for="[key, value] in Object.entries(detailRecord)" :key="key">
            <dt>{{ key.replaceAll("_", " ") }}</dt><dd>{{ detailValue(value) }}</dd>
          </template>
        </dl>
      </section>
    </div>
  </section>
</template>
