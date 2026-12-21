import type { Me } from "~/utils/types";

// Everything but shared issues needs a Discord login, when the bot has one set up.
export default defineNuxtRouteMiddleware(async (to) => {
  if (import.meta.server || to.path.startsWith("/shared/")) {
    return;
  }
  const me = useMe();
  if (!me.value) {
    try {
      me.value = await $fetch<Me>("/api/me");
    } catch {
      // The pages show that the bot can't be reached.
      return;
    }
  }
  if (me.value.auth && !me.value.logged_in) {
    return navigateTo(loginURL(to.fullPath), { external: true });
  }
});
