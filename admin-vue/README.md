# Nyle Store Admin (Vue)

This is a Vue 3/Vite port of the existing `admin-dashboard/` application. The Next.js dashboard is intentionally retained until the Vue version has been tested and its workflows verified.

## Run locally

```sh
npm install
npm run dev
```

The app runs at `http://localhost:5174`. By default, it calls the backend at `http://localhost:5000`. Set `VITE_API_URL` in an `admin-vue/.env` file to override the backend URL. Admin login uses the backend's HttpOnly cookies and all API requests include credentials.

## Build

```sh
npm run build
```

The Vue app covers the current admin dashboard areas: customer moderation, vendors, product/deal management, categories, orders, hero slides, vendor leads, newsletter, partner applications, reported issues, reviews, and settings/session information.
