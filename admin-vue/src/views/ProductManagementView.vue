<script setup>
import { computed, onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { apiRequest, jsonBody } from "../services/api.js";

const props = defineProps({
  mode: {
    type: String,
    default: "products",
    validator: (value) => ["products", "deals"].includes(value),
  },
});

const route = useRoute();
const router = useRouter();
const products = ref([]);
const pendingProducts = ref([]);
const categories = ref([]);
const vendors = ref([]);
const loading = ref(true);
const submitting = ref(false);
const error = ref("");
const message = ref("");
const search = ref("");
const categoryFilter = ref("");
const vendorFilter = ref("");
const dealFilter = ref("");
const editingProduct = ref(null);
const imageFiles = ref([]);
const imagePreviews = ref([]);
const showAdvanced = ref(false);
const showVariants = ref(false);
const showVendorForm = ref(false);
const deleteTarget = ref(null);
const deleteReason = ref("");
const rejectTarget = ref(null);
const rejectReason = ref("");
const rejectKind = ref("");
const features = ref([""]);
const tags = ref([""]);
const specifications = ref([{ key: "", value: "" }]);
const variants = ref([{ sku: `VAR-${Date.now()}-1`, price: "", stock: "", attributes: {} }]);

const blankForm = () => ({
  name: "",
  description: "",
  price: "",
  original_price: "",
  stock: "0",
  category: "",
  vendor_id: "",
  sku: `PROD-${Date.now()}`,
  weight: "",
  dimensions: "",
  brand: "",
  color: "",
  material: "",
  shipping_cost: "",
  free_shipping_threshold: "",
  estimated_delivery_days: "3",
  shipping_info: "",
  warranty_info: "",
  return_policy: "",
  product_type: "simple",
  is_featured: "false",
  is_bestseller: "false",
  is_hot_deal: "false",
  rating: "0",
  review_count: "0",
});
const form = reactive(blankForm());
const vendorForm = reactive({
  legal_name: "",
  email: "",
  phone: "",
  business_address: "",
  tax_id: "",
  business_type: "individual",
  shipping_policy: "",
  return_policy: "",
});

const filteredProducts = computed(() => products.value.filter((product) => {
  const term = search.value.trim().toLowerCase();
  const matchesSearch = !term
    || String(product.name || "").toLowerCase().includes(term)
    || String(product.sku || "").toLowerCase().includes(term);
  const matchesCategory = !categoryFilter.value || product.category === categoryFilter.value;
  const matchesVendor = !vendorFilter.value
    || String(product.vendor_id) === vendorFilter.value
    || product.vendor_name === vendorFilter.value;
  const isPendingDeal = product.deal_status === "pending" || product.is_deal_requested;
  const matchesDeal = !dealFilter.value
    || (dealFilter.value === "hot" && product.is_hot_deal)
    || (dealFilter.value === "pending" && isPendingDeal)
    || (dealFilter.value === "none" && !product.is_hot_deal && !product.is_deal_requested);
  return matchesSearch && matchesCategory && matchesVendor && matchesDeal;
}));

const pendingDeals = computed(() => products.value.filter(
  (product) => product.deal_status === "pending" || product.is_deal_requested,
));

function setFormValue(event) {
  const { name, value } = event.target;
  if (name === "name" && (!form.sku || form.sku.startsWith("PROD-")) && !editingProduct.value) {
    const sku = value.toUpperCase().replace(/[^A-Z0-9]/g, "").slice(0, 8);
    form.sku = sku ? `${sku}-${Date.now().toString().slice(-4)}` : `PROD-${Date.now()}`;
  }
  form[name] = value;
}

async function loadData() {
  loading.value = true;
  error.value = "";
  try {
    const [productRows, categoryRows, vendorRows, pendingRows] = await Promise.all([
      apiRequest("/api/admin/products"),
      apiRequest("/api/admin/categories"),
      apiRequest("/api/admin/vendors"),
      apiRequest("/api/admin/products/pending"),
    ]);
    products.value = Array.isArray(productRows) ? productRows : [];
    categories.value = Array.isArray(categoryRows) ? categoryRows : [];
    vendors.value = Array.isArray(vendorRows) ? vendorRows : vendorRows?.vendors || [];
    pendingProducts.value = Array.isArray(pendingRows) ? pendingRows : pendingRows?.products || [];
    applyEditQuery();
  } catch (requestError) {
    error.value = requestError.message || "Failed to load product management data.";
  } finally {
    loading.value = false;
  }
}

function applyEditQuery() {
  const id = Number(route.query.edit);
  if (!id) return;
  const product = products.value.find((row) => Number(row.id) === id);
  if (product) beginEdit(product);
}

function beginEdit(product) {
  editingProduct.value = product;
  Object.assign(form, blankForm(), {
    name: product.name || "",
    description: product.description || "",
    price: product.price == null ? "" : String(product.price),
    original_price: product.original_price == null ? "" : String(product.original_price),
    stock: String(product.stock ?? 0),
    category: product.category || "",
    vendor_id: product.vendor_id == null ? "" : String(product.vendor_id),
    sku: product.sku || "",
    free_shipping_threshold: product.free_shipping_threshold == null ? "" : String(product.free_shipping_threshold),
    product_type: product.product_type || "simple",
    weight: product.weight == null ? "" : String(product.weight),
    dimensions: product.dimensions || "",
    brand: product.brand || "",
    color: product.color || "",
    material: product.material || "",
    shipping_cost: product.shipping_cost == null ? "" : String(product.shipping_cost),
    estimated_delivery_days: String(product.estimated_delivery_days ?? 3),
    shipping_info: product.shipping_info || "",
    warranty_info: product.warranty_info || "",
    return_policy: product.return_policy || "",
    is_featured: product.is_featured ? "true" : "false",
    is_bestseller: product.is_bestseller ? "true" : "false",
    is_hot_deal: product.is_hot_deal ? "true" : "false",
    rating: String(product.rating ?? 0),
    review_count: String(product.review_count ?? 0),
  });
  features.value = Array.isArray(product.features) && product.features.length ? [...product.features] : [""];
  tags.value = Array.isArray(product.tags) && product.tags.length ? [...product.tags] : [""];
  specifications.value = product.specifications && typeof product.specifications === "object"
    ? Object.entries(product.specifications).map(([key, value]) => ({ key, value }))
    : [{ key: "", value: "" }];
  imageFiles.value = [];
  imagePreviews.value = [];
  router.replace({ path: route.path, query: {} });
  window.scrollTo({ top: 0, behavior: "smooth" });
}

function resetForm() {
  Object.assign(form, blankForm());
  editingProduct.value = null;
  imageFiles.value = [];
  imagePreviews.value = [];
  features.value = [""];
  tags.value = [""];
  specifications.value = [{ key: "", value: "" }];
  variants.value = [{ sku: `VAR-${Date.now()}-1`, price: "", stock: "", attributes: {} }];
  showAdvanced.value = false;
  showVariants.value = false;
  if (route.query.edit) router.replace({ path: route.path, query: {} });
}

function handleImageChange(event) {
  const files = Array.from(event.target.files || []);
  const remaining = Math.max(0, 6 - imageFiles.value.length);
  if (files.length > remaining) {
    error.value = "A product can have at most 6 uploaded images (1 main image and 5 gallery images).";
  }
  const accepted = files.slice(0, remaining);
  imageFiles.value.push(...accepted);
  accepted.forEach((file) => {
    const reader = new FileReader();
    reader.onload = () => imagePreviews.value.push(String(reader.result));
    reader.readAsDataURL(file);
  });
  event.target.value = "";
}

function removeImage(index) {
  imageFiles.value.splice(index, 1);
  imagePreviews.value.splice(index, 1);
}

function addListItem(list) {
  list.push("");
}

function appendProductFields(data) {
  Object.entries(form).forEach(([key, value]) => {
    if (value !== "" && value !== null && value !== undefined) data.append(key, value);
  });
  data.append("features", JSON.stringify(features.value.filter((item) => item.trim())));
  data.append("tags", JSON.stringify(tags.value.filter((item) => item.trim())));
  const specs = Object.fromEntries(
    specifications.value.filter((item) => item.key.trim() && item.value.trim())
      .map((item) => [item.key.trim(), item.value.trim()]),
  );
  data.append("specifications", JSON.stringify(specs));
}

async function saveProduct() {
  error.value = "";
  message.value = "";
  if (!form.name.trim() || !form.price || !form.vendor_id) {
    error.value = "Name, price, and vendor are required.";
    return;
  }
  submitting.value = true;
  try {
    const body = new FormData();
    appendProductFields(body);
    if (editingProduct.value) {
      if (imageFiles.value[0]) body.append("image", imageFiles.value[0]);
      let updated = await apiRequest(`/api/admin/products/${editingProduct.value.id}`, {
        method: "PUT",
        body,
      });
      const requestedHotDeal = form.is_hot_deal === "true";
      if (!!editingProduct.value.is_hot_deal !== requestedHotDeal) {
        const dealUpdate = await apiRequest(`/api/admin/products/${editingProduct.value.id}/toggle-hot-deal`, {
          method: "PUT",
          body: jsonBody({ is_hot_deal: requestedHotDeal }),
        });
        updated = { ...updated, ...dealUpdate };
      }
      products.value = products.value.map((product) => (
        product.id === editingProduct.value.id ? { ...product, ...updated } : product
      ));
      message.value = "Product updated successfully.";
    } else {
      imageFiles.value.slice(0, 1).forEach((file) => body.append("main_image", file));
      imageFiles.value.slice(1, 6).forEach((file) => body.append("gallery_images", file));
      if (showVariants.value) {
        const validVariants = variants.value.filter((variant) => variant.price && variant.stock);
        if (validVariants.length) body.append("variant_data", JSON.stringify(validVariants));
      }
      const created = await apiRequest("/api/admin/products", { method: "POST", body });
      products.value = [created, ...products.value];
      message.value = "Product created successfully.";
    }
    resetForm();
    await loadPendingProducts();
  } catch (requestError) {
    error.value = requestError.message || "Unable to save product.";
  } finally {
    submitting.value = false;
  }
}

async function createVendor() {
  error.value = "";
  if (!vendorForm.legal_name.trim() || !vendorForm.email.trim()) {
    error.value = "Vendor legal name and email are required.";
    return;
  }
  submitting.value = true;
  try {
    const data = new FormData();
    Object.entries(vendorForm).forEach(([key, value]) => data.append(key, value));
    const created = await apiRequest("/api/admin/vendors/create-or-select", { method: "POST", body: data });
    const id = created.vendor_id ?? created.id;
    form.vendor_id = String(id);
    showVendorForm.value = false;
    Object.assign(vendorForm, {
      legal_name: "", email: "", phone: "", business_address: "", tax_id: "",
      business_type: "individual", shipping_policy: "", return_policy: "",
    });
    await loadVendors();
    message.value = `Vendor ${created.vendor_name || "created"} is selected.`;
  } catch (requestError) {
    error.value = requestError.message || "Unable to create vendor.";
  } finally {
    submitting.value = false;
  }
}

async function loadVendors() {
  const result = await apiRequest("/api/admin/vendors");
  vendors.value = Array.isArray(result) ? result : result?.vendors || [];
}

async function loadPendingProducts() {
  try {
    const result = await apiRequest("/api/admin/products/pending");
    pendingProducts.value = Array.isArray(result) ? result : result?.products || [];
  } catch (requestError) {
    error.value = requestError.message || "Unable to load pending products.";
  }
}

async function toggleHotDeal(product) {
  error.value = "";
  try {
    const isHotDeal = !product.is_hot_deal;
    const updated = await apiRequest(`/api/admin/products/${product.id}/toggle-hot-deal`, {
      method: "PUT",
      body: jsonBody({ is_hot_deal: isHotDeal }),
    });
    products.value = products.value.map((row) => row.id === product.id
      ? { ...row, ...updated, deal_status: updated.deal_status || (isHotDeal ? "approved" : "none") }
      : row);
    message.value = isHotDeal ? "Product marked as a hot deal." : "Product removed from hot deals.";
  } catch (requestError) {
    error.value = requestError.message || "Unable to update hot-deal status.";
  }
}

async function approveDeal(product) {
  error.value = "";
  try {
    const result = await apiRequest(`/api/admin/products/${product.id}/approve-deal`, { method: "PUT" });
    products.value = products.value.map((row) => row.id === product.id
      ? { ...row, ...(result.product || {}), deal_status: "approved", is_hot_deal: true }
      : row);
    message.value = "Deal approved; product is now a hot deal.";
  } catch (requestError) {
    error.value = requestError.message || "Unable to approve deal.";
  }
}

function openReject(kind, product) {
  rejectKind.value = kind;
  rejectTarget.value = product;
  rejectReason.value = "";
}

async function rejectRequest() {
  if (!rejectTarget.value) return;
  const minimum = rejectKind.value === "deal" ? 5 : 10;
  if (rejectReason.value.trim().length < minimum) {
    error.value = `Please provide a rejection reason of at least ${minimum} characters.`;
    return;
  }
  submitting.value = true;
  error.value = "";
  try {
    const id = rejectTarget.value.id;
    const action = rejectKind.value === "deal" ? "reject-deal" : "reject";
    await apiRequest(`/api/admin/products/${id}/${action}`, {
      method: "PUT",
      body: jsonBody({ reason: rejectReason.value.trim() }),
    });
    if (rejectKind.value === "deal") {
      products.value = products.value.map((row) => row.id === id
        ? { ...row, deal_status: "rejected", is_deal_requested: false }
        : row);
    } else {
      pendingProducts.value = pendingProducts.value.filter((row) => row.id !== id);
      products.value = products.value.map((row) => row.id === id ? { ...row, status: "rejected" } : row);
    }
    rejectTarget.value = null;
    message.value = rejectKind.value === "deal" ? "Deal request rejected." : "Product rejected.";
  } catch (requestError) {
    error.value = requestError.message || "Unable to reject request.";
  } finally {
    submitting.value = false;
  }
}

async function approveProduct(product) {
  error.value = "";
  try {
    const result = await apiRequest(`/api/admin/products/${product.id}/approve`, { method: "PUT" });
    pendingProducts.value = pendingProducts.value.filter((row) => row.id !== product.id);
    const updated = result.product || { ...product, status: "approved" };
    products.value = products.value.map((row) => row.id === product.id ? { ...row, ...updated } : row);
    message.value = "Product approved successfully.";
  } catch (requestError) {
    error.value = requestError.message || "Unable to approve product.";
  }
}

function openDelete(product) {
  deleteTarget.value = product;
  deleteReason.value = "";
}

async function deleteProduct() {
  if (!deleteTarget.value || !deleteReason.value) return;
  submitting.value = true;
  error.value = "";
  try {
    await apiRequest(`/api/admin/products/${deleteTarget.value.id}`, {
      method: "DELETE",
      body: jsonBody({ reason: deleteReason.value }),
    });
    products.value = products.value.filter((row) => row.id !== deleteTarget.value.id);
    pendingProducts.value = pendingProducts.value.filter((row) => row.id !== deleteTarget.value.id);
    deleteTarget.value = null;
    message.value = "Product deleted and vendor notified.";
  } catch (requestError) {
    error.value = requestError.message || "Unable to delete product.";
  } finally {
    submitting.value = false;
  }
}

function visitEdit(product) {
  router.push({ path: "/dashboard/products", query: { edit: product.id } });
}

function formatPrice(value) {
  const amount = Number(value || 0);
  return `Ksh ${amount.toLocaleString()}`;
}

onMounted(loadData);
watch(() => route.query.edit, () => {
  if (!loading.value) applyEditQuery();
});
watch(() => props.mode, () => {
  search.value = "";
  categoryFilter.value = "";
  vendorFilter.value = "";
  dealFilter.value = "";
  loadData();
});
</script>

<template>
  <section class="page-content product-management">
    <div class="page-heading">
      <div>
        <h2>{{ mode === "deals" ? "Product catalog & hot deals" : "Product management" }}</h2>
        <p class="muted">
          {{ mode === "deals" ? "Review deal requests and manage product listings." : "Create and maintain products, vendors, and approvals." }}
        </p>
      </div>
      <div class="heading-actions">
        <router-link v-if="mode === 'products'" to="/dashboard/products/all" class="secondary-button">View all products & deals</router-link>
        <router-link v-else to="/dashboard/products" class="secondary-button">Create product</router-link>
        <button class="secondary-button" type="button" @click="loadData">Refresh</button>
      </div>
    </div>

    <p v-if="error" class="error-message" role="alert">{{ error }}</p>
    <p v-if="message" class="success-message" role="status">{{ message }}</p>
    <p v-if="loading" class="empty-state">Loading products…</p>

    <template v-else>
      <template v-if="mode === 'products'">
        <div class="management-grid">
          <section class="panel">
            <div class="panel-heading">
              <div>
                <h3>{{ editingProduct ? `Edit: ${editingProduct.name}` : "Create a product" }}</h3>
                <p class="muted">Required fields: product name, price, and vendor.</p>
              </div>
            </div>
            <form class="product-form" @submit.prevent="saveProduct">
              <div class="form-grid">
                <label>Product name *<input v-model.trim="form.name" name="name" required @input="setFormValue" /></label>
                <label>Price (KES) *<input v-model="form.price" name="price" type="number" min="0" step="0.01" required /></label>
                <label>Original price (KES)<input v-model="form.original_price" name="original_price" type="number" min="0" step="0.01" /></label>
                <label>Category
                  <select v-model="form.category" name="category">
                    <option value="">Select category</option>
                    <option v-for="category in categories" :key="category.id" :value="category.name">{{ category.name }}</option>
                  </select>
                </label>
                <label>Vendor *
                  <select v-model="form.vendor_id" name="vendor_id" required>
                    <option value="">Select vendor</option>
                    <option v-for="vendor in vendors" :key="vendor.id" :value="String(vendor.id)">{{ vendor.legal_name }}{{ vendor.email ? ` (${vendor.email})` : "" }}</option>
                  </select>
                </label>
                <label>SKU<input v-model="form.sku" name="sku" /></label>
                <label>Stock<input v-model="form.stock" name="stock" type="number" min="0" /></label>
                <label>Product type
                  <select v-model="form.product_type" name="product_type" :disabled="!!editingProduct" @change="showVariants = form.product_type === 'variable'">
                    <option value="simple">Simple</option><option value="variable">Variable (variants)</option><option value="digital">Digital</option>
                  </select>
                </label>
                <label>Brand<input v-model="form.brand" name="brand" /></label>
                <label>Color<input v-model="form.color" name="color" /></label>
                <label>Material<input v-model="form.material" name="material" /></label>
                <label>Weight (kg)<input v-model="form.weight" name="weight" type="number" min="0" step="0.01" /></label>
                <label>Dimensions<input v-model="form.dimensions" name="dimensions" placeholder="10x5x3 cm" /></label>
              </div>
              <label>Description<textarea v-model="form.description" name="description" rows="4" /></label>

              <div class="form-section">
                <div class="panel-heading"><h4>Features</h4><button type="button" class="text-button" @click="addListItem(features)">Add feature</button></div>
                <div v-for="(feature, index) in features" :key="`feature-${index}`" class="list-input">
                  <input v-model="features[index]" :aria-label="`Feature ${index + 1}`" placeholder="Product feature" />
                  <button type="button" class="text-button danger-text" @click="features.splice(index, 1)">Remove</button>
                </div>
              </div>
              <div class="form-section">
                <div class="panel-heading"><h4>Specifications</h4><button type="button" class="text-button" @click="specifications.push({ key: '', value: '' })">Add specification</button></div>
                <div v-for="(spec, index) in specifications" :key="`spec-${index}`" class="list-input spec-input">
                  <input v-model="spec.key" aria-label="Specification name" placeholder="Name (e.g. Processor)" />
                  <input v-model="spec.value" aria-label="Specification value" placeholder="Value" />
                  <button type="button" class="text-button danger-text" @click="specifications.splice(index, 1)">Remove</button>
                </div>
              </div>
              <div class="form-section">
                <div class="panel-heading"><h4>Tags</h4><button type="button" class="text-button" @click="addListItem(tags)">Add tag</button></div>
                <div v-for="(tag, index) in tags" :key="`tag-${index}`" class="list-input">
                  <input v-model="tags[index]" :aria-label="`Tag ${index + 1}`" placeholder="Product tag" />
                  <button type="button" class="text-button danger-text" @click="tags.splice(index, 1)">Remove</button>
                </div>
              </div>

              <div v-if="showVariants && !editingProduct" class="form-section">
                <div class="panel-heading"><h4>Variants</h4><button type="button" class="text-button" @click="variants.push({ sku: `VAR-${Date.now()}-${variants.length + 1}`, price: '', stock: '', attributes: {} })">Add variant</button></div>
                <div v-for="(variant, index) in variants" :key="`variant-${index}`" class="list-input">
                  <input v-model="variant.sku" aria-label="Variant SKU" placeholder="SKU" />
                  <input v-model="variant.price" aria-label="Variant price" type="number" min="0" placeholder="Price" />
                  <input v-model="variant.stock" aria-label="Variant stock" type="number" min="0" placeholder="Stock" />
                  <input v-model="variant.attributes.size" aria-label="Variant size" placeholder="Size" />
                  <input v-model="variant.attributes.color" aria-label="Variant color" placeholder="Color" />
                  <button type="button" class="text-button danger-text" @click="variants.splice(index, 1)">Remove</button>
                </div>
              </div>

              <div class="form-section">
                <h4>Shipping and policies</h4>
                <div class="form-grid">
                  <label>Shipping cost<input v-model="form.shipping_cost" name="shipping_cost" type="number" min="0" /></label>
                  <label>Free shipping threshold<input v-model="form.free_shipping_threshold" name="free_shipping_threshold" type="number" min="0" :disabled="!!editingProduct" /></label>
                  <label>Estimated delivery (days)<input v-model="form.estimated_delivery_days" name="estimated_delivery_days" type="number" min="1" /></label>
                  <label>Shipping info<input v-model="form.shipping_info" name="shipping_info" /></label>
                  <label>Warranty info<input v-model="form.warranty_info" name="warranty_info" /></label>
                  <label>Return policy<input v-model="form.return_policy" name="return_policy" /></label>
                </div>
              </div>

              <div class="form-section">
                <div class="panel-heading"><h4>Vendor</h4><button type="button" class="text-button" @click="showVendorForm = !showVendorForm">{{ showVendorForm ? "Cancel" : "Create new vendor" }}</button></div>
                <div v-if="showVendorForm" class="form-grid vendor-form">
                  <label>Legal name *<input v-model="vendorForm.legal_name" required /></label>
                  <label>Email *<input v-model="vendorForm.email" type="email" required /></label>
                  <label>Phone<input v-model="vendorForm.phone" type="tel" /></label>
                  <label>Tax ID<input v-model="vendorForm.tax_id" /></label>
                  <label>Business type
                    <select v-model="vendorForm.business_type"><option value="individual">Individual</option><option value="llc">LLC</option><option value="corporation">Corporation</option><option value="partnership">Partnership</option></select>
                  </label>
                  <label>Business address<input v-model="vendorForm.business_address" /></label>
                  <button type="button" class="secondary-button" :disabled="submitting" @click="createVendor">Create and select vendor</button>
                </div>
              </div>

              <button type="button" class="text-button" @click="showAdvanced = !showAdvanced">{{ showAdvanced ? "Hide" : "Show" }} advanced options</button>
              <div v-if="showAdvanced" class="form-section">
                <div class="form-grid">
                  <label class="check-label"><input v-model="form.is_featured" type="checkbox" true-value="true" false-value="false" /> Featured</label>
                  <label class="check-label"><input v-model="form.is_bestseller" type="checkbox" true-value="true" false-value="false" /> Bestseller</label>
                  <label class="check-label"><input v-model="form.is_hot_deal" type="checkbox" true-value="true" false-value="false" /> Hot deal</label>
                  <label>Rating<input v-model="form.rating" type="number" min="0" max="5" step="0.1" :disabled="!!editingProduct" /></label>
                  <label>Review count<input v-model="form.review_count" type="number" min="0" :disabled="!!editingProduct" /></label>
                </div>
              </div>

              <div class="form-section">
                <h4>Product images</h4>
                <p class="muted">Create supports 1 main image and up to 5 gallery images. Edit replaces only the main image.</p>
                <input type="file" accept="image/*" multiple @change="handleImageChange" />
                <div v-if="imagePreviews.length" class="image-previews">
                  <div v-for="(preview, index) in imagePreviews" :key="preview" class="image-preview">
                    <img :src="preview" :alt="`Product image ${index + 1}`" />
                    <span v-if="index === 0" class="image-label">Main</span>
                    <button type="button" aria-label="Remove image" @click="removeImage(index)">×</button>
                  </div>
                </div>
              </div>
              <div class="form-actions">
                <button class="primary-button" type="submit" :disabled="submitting">{{ submitting ? "Saving…" : editingProduct ? "Update product" : "Create product" }}</button>
                <button v-if="editingProduct" class="secondary-button" type="button" @click="resetForm">Cancel edit</button>
              </div>
            </form>
          </section>

          <aside class="panel side-panel">
            <div><h3>Inventory management</h3><p class="muted">Manage deals, stock, vendor assignments, and product approval from the full catalog.</p><router-link class="primary-button" to="/dashboard/products/all">Show all products</router-link></div>
            <div class="quick-tips"><h4>Quick tips</h4><p>Product images and detailed specifications help customers make informed decisions.</p><p>Marking a product as a hot deal features it on the storefront.</p></div>
          </aside>
        </div>

        <section class="panel approval-panel">
          <div class="panel-heading">
            <div><h3>Products awaiting approval</h3><p class="muted">{{ pendingProducts.length }} pending product{{ pendingProducts.length === 1 ? "" : "s" }}</p></div>
            <button type="button" class="secondary-button" @click="loadPendingProducts">Refresh approvals</button>
          </div>
          <div v-if="pendingProducts.length" class="compact-list">
            <article v-for="product in pendingProducts" :key="product.id" class="compact-row">
              <div class="product-ident">
                <img v-if="product.image_url" :src="product.image_url" :alt="product.name" />
                <div><strong>{{ product.name }}</strong><small>{{ product.vendor_name || "Vendor" }} · {{ formatPrice(product.price) }}</small></div>
              </div>
              <div class="row-actions">
                <button class="small-button success-button" type="button" @click="approveProduct(product)">Approve</button>
                <button class="small-button danger-button" type="button" @click="openReject('product', product)">Reject</button>
              </div>
            </article>
          </div>
          <p v-else class="muted">No pending products.</p>
        </section>
      </template>

      <template v-else>
        <div v-if="pendingDeals.length" class="notice-banner">
          <div><strong>{{ pendingDeals.length }} deal request{{ pendingDeals.length === 1 ? "" : "s" }} awaiting approval</strong><p>Vendors have submitted products to be featured as Hot Deals.</p></div>
          <button type="button" class="secondary-button" @click="dealFilter = 'pending'">Review pending</button>
        </div>
        <div class="panel catalog-panel">
          <div class="panel-heading">
            <div><h3>Product catalog</h3><p class="muted">Manage all products ({{ filteredProducts.length }} of {{ products.length }})</p></div>
          </div>
          <div class="filters">
            <input v-model="search" aria-label="Search products" placeholder="Search by name or SKU…" />
            <select v-model="categoryFilter" aria-label="Filter by category"><option value="">All categories</option><option v-for="category in categories" :key="category.id" :value="category.name">{{ category.name }}</option></select>
            <select v-model="vendorFilter" aria-label="Filter by vendor"><option value="">All vendors</option><option v-for="vendor in vendors" :key="vendor.id" :value="String(vendor.id)">{{ vendor.legal_name }}</option></select>
            <select v-model="dealFilter" aria-label="Filter by deal status"><option value="">All deal statuses</option><option value="hot">Hot deals</option><option value="pending">Pending deals</option><option value="none">No deal</option></select>
          </div>
          <div class="table-wrap">
            <table>
              <thead><tr><th>Product</th><th>Category</th><th>Price</th><th>Stock</th><th>Vendor</th><th>Deal status</th><th>Actions</th></tr></thead>
              <tbody>
                <tr v-for="product in filteredProducts" :key="product.id" :class="{ 'pending-row': product.deal_status === 'pending' || product.is_deal_requested }">
                  <td><div class="product-ident"><img v-if="product.image_url" :src="product.image_url" :alt="product.name" /><div><strong>{{ product.name }}</strong><small>{{ product.sku || "NO-SKU" }}</small></div></div></td>
                  <td>{{ product.category || "Uncategorized" }}</td>
                  <td>{{ formatPrice(product.price) }}<small v-if="Number(product.discount_percentage) > 0" class="discount-label">{{ product.discount_percentage }}% off requested</small></td>
                  <td :class="{ 'low-stock': Number(product.stock) <= 5 }">{{ product.stock ?? 0 }} units</td>
                  <td>{{ product.vendor_name || "System Admin" }}</td>
                  <td>
                    <span v-if="product.is_hot_deal && product.deal_status === 'approved'" class="status-badge hot-badge">Hot deal</span>
                    <span v-else-if="product.deal_status === 'pending' || product.is_deal_requested" class="status-badge pending-badge">Deal pending</span>
                    <span v-else-if="product.deal_status === 'rejected'" class="status-badge rejected-badge">Rejected</span>
                    <span v-else class="muted">—</span>
                  </td>
                  <td><div class="row-actions">
                    <template v-if="product.deal_status === 'pending' || product.is_deal_requested">
                      <button class="small-button success-button" type="button" @click="approveDeal(product)">Approve deal</button>
                      <button class="small-button danger-button" type="button" @click="openReject('deal', product)">Reject deal</button>
                    </template>
                    <button class="small-button" type="button" @click="toggleHotDeal(product)">{{ product.is_hot_deal ? "Remove hot deal" : "Mark hot deal" }}</button>
                    <a class="small-button" :href="`https://nyle-store.onrender.com/products/${product.id}`" target="_blank" rel="noopener noreferrer">View</a>
                    <button class="small-button" type="button" @click="visitEdit(product)">Edit</button>
                    <button class="small-button danger-button" type="button" @click="openDelete(product)">Delete</button>
                  </div></td>
                </tr>
                <tr v-if="!filteredProducts.length"><td colspan="7" class="empty-table">No products found.</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>
    </template>

    <div v-if="deleteTarget" class="modal-backdrop" role="presentation" @click.self="deleteTarget = null">
      <section class="modal-card" role="dialog" aria-modal="true" aria-labelledby="delete-title">
        <h3 id="delete-title">Confirm product deletion</h3>
        <p>This action is permanent. The vendor will be notified.</p>
        <label>Reason for removal *
          <select v-model="deleteReason">
            <option value="">Select a reason…</option><option>Inappropriate Content</option><option>Counterfeit/Fake Product</option><option>Policy Violation</option><option>Duplicate Listing</option><option>Out of Stock/Unavailable</option><option>Incorrect Categorization</option><option>Other</option>
          </select>
        </label>
        <div class="modal-actions"><button class="secondary-button" type="button" @click="deleteTarget = null">Cancel</button><button class="danger-button" type="button" :disabled="!deleteReason || submitting" @click="deleteProduct">{{ submitting ? "Deleting…" : "Delete product" }}</button></div>
      </section>
    </div>
    <div v-if="rejectTarget" class="modal-backdrop" role="presentation" @click.self="rejectTarget = null">
      <section class="modal-card" role="dialog" aria-modal="true" aria-labelledby="reject-title">
        <h3 id="reject-title">Reject {{ rejectKind === "deal" ? "deal request" : "product" }}</h3>
        <p>The vendor will be notified with your feedback.</p>
        <label>Reason (at least {{ rejectKind === "deal" ? 5 : 10 }} characters)
          <textarea v-model="rejectReason" rows="4" :minlength="rejectKind === 'deal' ? 5 : 10" />
        </label>
        <div class="modal-actions"><button class="secondary-button" type="button" @click="rejectTarget = null">Cancel</button><button class="danger-button" type="button" :disabled="rejectReason.trim().length < (rejectKind === 'deal' ? 5 : 10) || submitting" @click="rejectRequest">{{ submitting ? "Rejecting…" : "Reject" }}</button></div>
      </section>
    </div>
  </section>
</template>

<style scoped>
.product-management { display: grid; gap: 1.25rem; }
.heading-actions, .form-actions, .modal-actions { display: flex; align-items: center; gap: .65rem; flex-wrap: wrap; }
.management-grid { display: grid; grid-template-columns: minmax(0, 2fr) minmax(230px, .8fr); gap: 1rem; align-items: start; }
.product-form { display: grid; gap: 1rem; }
.form-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .85rem; }
.product-form label, .modal-card label { display: grid; gap: .4rem; font-size: .88rem; font-weight: 600; }
.product-form input, .product-form select, .product-form textarea, .filters input, .filters select, .modal-card textarea, .modal-card select {
  width: 100%; min-width: 0; padding: .65rem .75rem; border: 1px solid var(--border, #d6dbe2); border-radius: .55rem; background: var(--surface, #fff); color: inherit; font: inherit;
}
.product-form textarea, .modal-card textarea { resize: vertical; }
.form-section { border-top: 1px solid var(--border, #e1e5eb); padding-top: .9rem; display: grid; gap: .65rem; }
.form-section h4, .quick-tips h4 { margin: 0; }
.panel-heading { display: flex; justify-content: space-between; align-items: center; gap: 1rem; }
.panel-heading h3, .panel-heading h4 { margin: 0; }
.list-input { display: flex; gap: .5rem; align-items: center; }
.list-input input { flex: 1; }
.spec-input { display: grid; grid-template-columns: 1fr 1fr auto; }
.text-button { color: #1769aa; background: transparent; border: 0; padding: .35rem; cursor: pointer; font: inherit; }
.danger-text { color: #b42318; }
.side-panel { display: grid; gap: 1rem; }
.quick-tips { padding: .9rem; border-radius: .7rem; background: var(--surface-muted, #f3f6f9); }
.quick-tips p { font-size: .86rem; }
.check-label { display: flex !important; align-items: center; gap: .5rem !important; }
.check-label input { width: auto; }
.image-previews { display: flex; flex-wrap: wrap; gap: .65rem; margin-top: .75rem; }
.image-preview { position: relative; width: 86px; height: 86px; }
.image-preview img, .product-ident img { width: 100%; height: 100%; object-fit: cover; border-radius: .5rem; }
.image-preview button { position: absolute; top: .15rem; right: .15rem; border: 0; border-radius: 50%; width: 1.4rem; height: 1.4rem; cursor: pointer; }
.image-label { position: absolute; bottom: .2rem; left: .2rem; background: #1769aa; color: white; font-size: .65rem; padding: .1rem .25rem; border-radius: .2rem; }
.notice-banner { display: flex; justify-content: space-between; align-items: center; gap: 1rem; border: 1px solid #f1c56c; border-radius: .8rem; padding: 1rem; background: #fff8e6; }
.notice-banner p { margin: .25rem 0 0; }
.filters { display: grid; grid-template-columns: 1.5fr repeat(3, 1fr); gap: .6rem; margin: 1rem 0; }
.table-wrap { width: 100%; overflow-x: auto; }
table { width: 100%; border-collapse: collapse; text-align: left; }
th, td { padding: .75rem; border-bottom: 1px solid var(--border, #e6e9ed); vertical-align: middle; }
th { font-size: .77rem; text-transform: uppercase; letter-spacing: .04em; }
.product-ident { display: flex; align-items: center; gap: .65rem; min-width: 145px; }
.product-ident img { width: 42px; height: 42px; flex: 0 0 auto; }
.product-ident small, td small { display: block; opacity: .7; font-size: .75rem; }
.row-actions { display: flex; gap: .35rem; justify-content: flex-end; flex-wrap: wrap; }
.small-button, .success-button, .danger-button { display: inline-flex; align-items: center; justify-content: center; border: 1px solid var(--border, #d6dbe2); border-radius: .45rem; background: var(--surface, #fff); color: inherit; padding: .38rem .55rem; cursor: pointer; text-decoration: none; font: inherit; font-size: .78rem; }
.success-button { color: #157347; border-color: #9bd3b2; }
.danger-button { color: #b42318; border-color: #efb4b0; }
.primary-button, .secondary-button { display: inline-flex; align-items: center; justify-content: center; border-radius: .55rem; padding: .62rem .85rem; cursor: pointer; font: inherit; text-decoration: none; border: 1px solid transparent; }
.primary-button { background: #1769aa; color: white; }
.secondary-button { background: var(--surface, white); border-color: var(--border, #d6dbe2); color: inherit; }
button:disabled { opacity: .55; cursor: not-allowed; }
.status-badge { display: inline-block; border-radius: 1rem; padding: .25rem .55rem; font-size: .72rem; white-space: nowrap; }
.hot-badge { color: #a42b1b; background: #ffe4dc; }
.pending-badge { color: #8a5b00; background: #fff1c2; }
.rejected-badge { color: #a42b1b; background: #fce4e4; }
.pending-row { background: #fff9eb; }
.discount-label { color: #217a45; }
.low-stock { color: #b42318; font-weight: 700; }
.empty-table { text-align: center; padding: 2rem; color: #667085; }
.approval-panel { margin-top: .25rem; }
.compact-list { display: grid; }
.compact-row { display: flex; justify-content: space-between; align-items: center; gap: 1rem; padding: .75rem 0; border-bottom: 1px solid var(--border, #e6e9ed); }
.modal-backdrop { position: fixed; inset: 0; z-index: 20; display: grid; place-items: center; padding: 1rem; background: rgb(0 0 0 / 55%); }
.modal-card { display: grid; gap: 1rem; width: min(100%, 440px); border-radius: .9rem; padding: 1.25rem; background: var(--surface, white); box-shadow: 0 1rem 3rem rgb(0 0 0 / 25%); }
.modal-card h3, .modal-card p { margin: 0; }
.modal-actions { justify-content: flex-end; }
@media (max-width: 900px) {
  .management-grid { grid-template-columns: 1fr; }
  .filters { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (max-width: 560px) {
  .form-grid, .filters { grid-template-columns: 1fr; }
  .spec-input { grid-template-columns: 1fr; }
  .notice-banner, .compact-row { align-items: flex-start; flex-direction: column; }
  .row-actions { justify-content: flex-start; }
}
</style>
