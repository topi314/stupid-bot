<script setup lang="ts">
import type { DropdownMenuItem, NavigationMenuItem } from "@nuxt/ui";

const me = useMe();

async function logout() {
  await $fetch("/api/discord/logout", { method: "POST" });
  window.location.href = "/";
}

const userMenu = computed<DropdownMenuItem[][]>(() => [
  [{ label: me.value?.name ?? "", type: "label", avatar: { src: me.value?.avatar_url || undefined } }],
  [{ label: "Log out", icon: "i-lucide-log-out", onSelect: () => logout() }],
]);

// An issue's own page belongs to the Issues link, which the router doesn't see as its parent.
const route = useRoute();
const links = computed<NavigationMenuItem[]>(() => [
  { label: "Overview", to: "/", icon: "i-lucide-layout-dashboard", exact: true },
  { label: "Issues", to: "/issues", icon: "i-lucide-circle-dot", active: route.path.startsWith("/issues") },
  { label: "Notes", to: "/notes", icon: "i-lucide-notebook-pen" },
  { label: "Previews", to: "/previews", icon: "i-lucide-monitor-play" },
]);
</script>

<template>
  <div class="flex min-h-screen flex-col">
    <UHeader to="/" title="stupid-bot" mode="slideover">
      <template #title>
        <span class="flex items-center gap-2">
          <UIcon name="i-lucide-cat" class="size-7 text-primary" />
          <span class="text-lg font-bold">stupid-bot</span>
        </span>
      </template>

      <UNavigationMenu :items="links" />

      <template #right>
        <UColorModeButton />
        <UDropdownMenu v-if="me?.logged_in" :items="userMenu">
          <UButton
            color="neutral"
            variant="ghost"
            :avatar="{ src: me.avatar_url || undefined, alt: me.name }"
            :label="me.name"
            class="max-sm:[&>span:last-child]:hidden"
          />
        </UDropdownMenu>
      </template>

      <template #body>
        <UNavigationMenu :items="links" orientation="vertical" />
      </template>
    </UHeader>

    <UMain class="flex-1">
      <UContainer class="py-8">
        <slot />
      </UContainer>
    </UMain>
  </div>
</template>
