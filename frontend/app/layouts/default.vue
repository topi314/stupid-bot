<script setup lang="ts">
import type { NavigationMenuItem } from "@nuxt/ui";

const links: NavigationMenuItem[] = [
  { label: "Overview", to: "/", icon: "i-lucide-layout-dashboard", exact: true },
  { label: "Issues", to: "/issues", icon: "i-lucide-circle-dot" },
  { label: "Notes", to: "/notes", icon: "i-lucide-notebook-pen" },
];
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
