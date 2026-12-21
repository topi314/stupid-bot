<script setup lang="ts">
import type { Overview } from "~/utils/types";

const { data: overview, status, error, refresh } = useFetch<Overview>("/api/overview", { lazy: true, server: false });

// Refresh now and then, so the connection and latency stay current.
const timer = setInterval(() => refresh(), 30_000);
onBeforeUnmount(() => clearInterval(timer));

const stats = computed(() => {
  const o = overview.value;
  if (!o) {
    return [];
  }
  return [
    { label: "Notes", value: o.notes, icon: "i-lucide-notebook-pen", to: "/notes" },
    { label: "Open issues", value: o.issues.open + o.issues.in_progress, icon: "i-lucide-circle-dot", to: "/issues" },
    { label: "Counters", value: o.counters, icon: "i-lucide-mouse-pointer-click" },
    { label: "Clicks", value: o.clicks, icon: "i-lucide-hand" },
    { label: "User installs", value: o.bot.user_installs ?? "?", icon: "i-lucide-users" },
  ];
});
</script>

<template>
  <div class="space-y-6">
    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' && !overview" class="space-y-4">
      <USkeleton class="h-28 w-full" />
      <div class="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <USkeleton v-for="i in 5" :key="i" class="h-24" />
      </div>
    </div>
    <template v-else-if="overview">
      <UCard>
        <div class="flex flex-col gap-4 sm:flex-row sm:items-center">
          <UAvatar :src="overview.bot.avatar_url || undefined" :alt="overview.bot.name" icon="i-lucide-cat" size="3xl" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <h1 class="text-2xl font-semibold">{{ overview.bot.name || "stupid-bot" }}</h1>
              <UBadge v-if="overview.bot.connected" color="success" variant="subtle" icon="i-lucide-wifi" :label="`Connected · ${overview.bot.latency_ms} ms`" />
              <UBadge v-else color="error" variant="subtle" icon="i-lucide-wifi-off" label="Not connected" />
            </div>
            <p class="mt-1 text-sm text-muted">
              Up for {{ formatUptime(overview.bot.started_at) }} · {{ overview.bot.commands }} commands · {{ overview.bot.version }} · {{ overview.bot.commit.slice(0, 7) }} ({{ overview.bot.go_version }})
            </p>
          </div>
        </div>
      </UCard>

      <div class="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <component :is="stat.to ? resolveComponent('NuxtLink') : 'div'" v-for="stat in stats" :key="stat.label" :to="stat.to">
          <UCard class="h-full" :class="stat.to ? 'transition hover:ring-primary' : ''">
            <div class="flex items-center gap-3">
              <UIcon :name="stat.icon" class="size-6 text-primary" />
              <div>
                <p class="text-2xl font-semibold tabular-nums">{{ stat.value }}</p>
                <p class="text-sm text-muted">{{ stat.label }}</p>
              </div>
            </div>
          </UCard>
        </component>
      </div>

      <UCard>
        <template #header>
          <h2 class="font-semibold">Top counters</h2>
          <p class="text-sm text-muted">The <code>/counter</code> buttons with the most clicks.</p>
        </template>
        <p v-if="!overview.top_counters.length" class="text-muted">Nobody made a counter yet.</p>
        <ol v-else class="space-y-2">
          <li v-for="(counter, i) in overview.top_counters" :key="counter.id" class="flex items-center gap-3">
            <span class="w-6 text-right text-sm text-dimmed tabular-nums">{{ i + 1 }}.</span>
            <span class="w-24 text-sm text-muted">Counter #{{ counter.id }}</span>
            <UProgress :model-value="counter.count" :max="Math.max(overview.top_counters[0]!.count, 1)" class="flex-1" />
            <span class="w-16 text-right font-medium tabular-nums">{{ counter.count }}</span>
          </li>
        </ol>
      </UCard>
    </template>
  </div>
</template>
