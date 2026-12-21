// The website is a static single page app: `nuxt generate` builds it into .output/public,
// which the Go bot embeds and serves next to its API (see embed.go).
// It has no login of its own, put it behind a proxy which handles that (like Authelia).
const backend = process.env.STUPIDBOT_BACKEND_URL || "http://127.0.0.1:8080";

export default defineNuxtConfig({
  ssr: false,
  // The same code builds the same files. Nuxt otherwise stamps a random build id into every page.
  buildId: "stupid-bot",
  experimental: {
    // The app manifest (_nuxt/builds/latest.json) checks for new deployments, which a static single page app doesn't
    // need. It would also be cached forever with the rest of _nuxt/.
    appManifest: false,
  },
  compatibilityDate: "2026-01-01",
  modules: ["@nuxt/ui"],
  css: ["~/assets/css/main.css"],
  devtools: { enabled: false },
  ui: {
    // System fonts, so builds don't download any.
    fonts: false,
  },
  icon: {
    // There is no Nitro server in a static build to serve icons from, so bundle the used ones.
    provider: process.env.NODE_ENV === "development" ? "server" : "none",
    // Off /api, which the dev server forwards to the bot.
    localApiEndpoint: "/_nuxt_icon",
    clientBundle: {
      scan: { globInclude: ["**/*.{vue,ts}"], globExclude: ["node_modules", ".nuxt", ".output", "dist"] },
      sizeLimitKb: 1024,
    },
  },
  colorMode: {
    preference: "dark",
  },
  nitro: {
    preset: "static",
    hooks: {
      // Nuxt writes the build time into each page as prerenderedAt, which a single page app doesn't use. Zeroing it
      // keeps builds of the same code identical.
      "prerender:generate"(route) {
        route.contents = route.contents?.replace(/("prerenderedAt":1,"serverRendered":2\},)\d+/, (_, head: string) => `${head}0`);
      },
    },
  },
  app: {
    head: {
      title: "stupid-bot",
      htmlAttrs: { lang: "en" },
      meta: [
        { name: "viewport", content: "width=device-width, initial-scale=1" },
        { name: "robots", content: "noindex" },
        { name: "theme-color", content: "#5c5fea" },
      ],
      link: [{ rel: "icon", type: "image/svg+xml", href: "/favicon.svg" }],
    },
  },
  vite: {
    server: {
      // `npm run dev` talks to the Go bot for the API.
      proxy: {
        "/api": { target: backend, changeOrigin: false },
      },
    },
  },
});
