# Nyle Store Admin (Vue)

This is the Vue 3/Vite admin application. The legacy TypeScript/Next.js `admin-dashboard/` is left untouched for later removal and is not the admin API target.

## Run locally

```sh
npm install
npm run dev
```

The app runs at `http://localhost:5174`. By default, it calls the Go backend at `http://localhost:5000`. Set `VITE_API_URL` in an `admin-vue/.env` file to the Go API origin to override it. The origin may include a trailing `/api`; requests include credentials and use the backend's HttpOnly cookies.

For Render, set `VITE_API_URL` to the deployed Go service URL in the environment used to build the Vue app. Configure the Go service's `ADMIN_URL` to the exact deployed Vue origin so credentialed API requests pass CORS checks.

## Build

```sh
npm run build
```

The Vue app covers the current admin dashboard areas: customer moderation, vendors, product/deal management, categories, orders, hero slides, vendor leads, newsletter, partner applications, reported issues, reviews, and settings/session information.
