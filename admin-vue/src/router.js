import { createRouter, createWebHistory } from "vue-router";
import { verifyAdmin } from "./services/auth.js";
import LoginView from "./views/LoginView.vue";
import DashboardView from "./views/DashboardView.vue";
import FeatureView from "./views/FeatureView.vue";
import ProductManagementView from "./views/ProductManagementView.vue";

const featureRoute = (path, title, feature) => ({
  path,
  component: FeatureView,
  props: { title, feature },
  meta: { title },
});

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: "/login", component: LoginView, meta: { public: true } },
    { path: "/", redirect: "/dashboard" },
    { path: "/dashboard", component: DashboardView, meta: { title: "Dashboard" } },
    { path: "/dashboard/products", component: ProductManagementView, props: { mode: "products" }, meta: { title: "Products" } },
    { path: "/dashboard/products/all", component: ProductManagementView, props: { mode: "deals" }, meta: { title: "Product catalog" } },
    featureRoute("/dashboard/vendors", "Vendor management", "vendors"),
    featureRoute("/dashboard/categories", "Categories", "categories"),
    featureRoute("/dashboard/orders", "Orders", "orders"),
    featureRoute("/dashboard/hero", "Hero slides", "hero"),
    featureRoute("/dashboard/leads", "Vendor leads", "leads"),
    featureRoute("/dashboard/newsletter", "Newsletter", "newsletter"),
    featureRoute("/dashboard/partners", "Partner applications", "partners"),
    featureRoute("/dashboard/reports", "Reported issues", "reports"),
    featureRoute("/dashboard/reviews", "Store reviews", "reviews"),
    featureRoute("/dashboard/settings", "Settings", "settings"),
    { path: "/dashboard/adminAuth", redirect: "/dashboard" },
    { path: "/:pathMatch(.*)*", redirect: "/dashboard" },
  ],
});

router.beforeEach(async (to) => {
  if (to.meta.public) return true;
  try {
    await verifyAdmin();
    return true;
  } catch {
    return { path: "/login", query: { reason: "unauthorized", next: to.fullPath } };
  }
});

export default router;
