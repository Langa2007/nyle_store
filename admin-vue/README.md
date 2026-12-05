# Nyle Store Admin (Vue)

This is the Vue 3/Vite admin application and it uses the Go backend.

## Run locally

```sh
npm install
npm run dev
```

The app runs at `http://localhost:5174` and calls `https://nyle-store.onrender.com` by default. To use a local Go backend instead, set `VITE_API_URL=http://localhost:5000` in `admin-vue/.env.local` or in the shell that starts Vite. The origin may include a trailing `/api`; requests include credentials and use the backend's HttpOnly cookies.

For a frontend deployment, set `VITE_API_URL` to the Go service URL in the environment used to build the Vue app if overriding the default. Configure the Go service's `ADMIN_URL` to the exact deployed Vue origin when it is not already in the backend's allowed origins.

## Build

```sh
npm run build
```

The Vue app covers the current admin dashboard areas: customer moderation, vendors, product/deal management, categories, orders, hero slides, vendor leads, newsletter, partner applications, reported issues, reviews, and settings/session information.
