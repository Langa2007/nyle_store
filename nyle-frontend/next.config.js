const configuredApiUrl =
  process.env.NEXT_PUBLIC_API_URL || "http://localhost:5000";
const normalizedApiUrl = configuredApiUrl
  .replace(/\/+$/, "")
  .replace(/\/api$/, "");

module.exports = {
  env: {
    NEXT_PUBLIC_API_URL: normalizedApiUrl,
  },
};
