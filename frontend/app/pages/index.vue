<script setup lang="ts">
import type { Overview } from "~/utils/types";

const { data: overview, status, error, refresh } = useFetch<Overview>("/api/overview", { lazy: true, server: false });

// Logging in with Discord comes back here and says how it went.
const route = useRoute();
const router = useRouter();
const toast = useToast();
onMounted(() => {
  const servers = route.query.discord_servers;
  const problem = route.query.discord_error;
  if (typeof servers === "string") {
    toast.add({
      title: `Saved the names of ${servers} servers`,
      color: "success",
      icon: "i-lucide-check",
    });
  } else if (typeof problem === "string") {
    toast.add({
      title: problem,
      color: "error",
      icon: "i-lucide-circle-alert",
    });
  } else {
    return;
  }
  router.replace({ query: {} });
});

// Refresh now and then, so the connection and latency stay current.
const timer = setInterval(() => refresh(), 30_000);
onBeforeUnmount(() => clearInterval(timer));

// The stats that lead somewhere are links. resolveComponent only works here, not in the template.
const NuxtLink = resolveComponent("NuxtLink");

const stats = computed(() => {
  const o = overview.value;
  if (!o) {
    return [];
  }
  return [
    {
      label: "Notes",
      value: o.notes,
      icon: "i-lucide-notebook-pen",
      to: "/notes",
    },
    {
      label: "Open issues",
      value: o.issues.open + o.issues.in_progress,
      icon: "i-lucide-circle-dot",
      to: "/issues",
    },
    {
      label: "Counters",
      value: o.counters,
      icon: "i-lucide-mouse-pointer-click",
      to: { hash: "#top-counters" },
    },
    {
      label: "Clicks",
      value: o.clicks,
      icon: "i-lucide-hand",
      to: { hash: "#top-counters" },
    },
    {
      label: "User installs",
      value: o.bot.user_installs ?? "?",
      icon: "i-lucide-users",
      to: undefined,
    },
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
              <h1 class="text-2xl font-semibold">
                {{ overview.bot.name || "stupid-bot" }}
              </h1>
              <UBadge
                v-if="overview.bot.connected"
                color="success"
                variant="subtle"
                icon="i-lucide-wifi"
                :label="`Connected · ${overview.bot.latency_ms} ms`"
              />
              <UBadge v-else color="error" variant="subtle" icon="i-lucide-wifi-off" label="Not connected" />
            </div>
            <p class="mt-1 text-sm text-muted">
              Up for {{ formatUptime(overview.bot.started_at) }} · {{ overview.bot.commands }} commands · {{ overview.bot.version }} ·
              {{ overview.bot.commit.slice(0, 7) }} ({{ overview.bot.go_version }})
            </p>
          </div>
          <UButton
            v-if="overview.bot.discord_login"
            to="/api/discord/login?rd=/"
            external
            icon="i-lucide-refresh-cw"
            label="Refresh names"
            color="neutral"
            variant="subtle"
            title="Log in with Discord to read the names of your servers, which the bot can't look up itself, and look up user names again"
            class="self-start sm:self-center"
          />
        </div>
      </UCard>

      <div class="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <component :is="stat.to ? NuxtLink : 'div'" v-for="stat in stats" :key="stat.label" :to="stat.to" class="group">
          <UCard class="h-full transition" :class="stat.to ? 'group-hover:bg-elevated group-hover:ring-primary/50' : ''">
            <div class="flex items-center gap-3">
              <UIcon :name="stat.icon" class="size-6 text-primary" />
              <div class="flex-1">
                <p class="text-2xl font-semibold tabular-nums">
                  {{ stat.value }}
                </p>
                <p class="text-sm text-muted">{{ stat.label }}</p>
              </div>
              <UIcon v-if="stat.to" name="i-lucide-chevron-right" class="size-5 text-dimmed transition group-hover:translate-x-0.5 group-hover:text-primary" />
            </div>
          </UCard>
        </component>
      </div>

      <div class="grid gap-6 lg:grid-cols-2">
        <UCard>
          <template #header>
            <div class="flex items-center justify-between gap-3">
              <h2 class="font-semibold">Open issues</h2>
              <UButton to="/issues" label="All issues" trailing-icon="i-lucide-arrow-right" color="neutral" variant="ghost" size="sm" />
            </div>
          </template>
          <p v-if="!overview.open_issues.length" class="text-muted">Nothing to do.</p>
          <ul v-else class="-my-1">
            <li v-for="issue in overview.open_issues" :key="issue.id">
              <NuxtLink
                :to="{ path: '/issues', query: { issue: String(issue.id) } }"
                class="-mx-2 flex items-center gap-3 rounded-md px-2 py-1.5 transition hover:bg-elevated"
              >
                <UIcon :name="issueStatus(issue.status).icon" class="size-4 shrink-0" :class="issueStatus(issue.status).iconClass" />
                <span class="text-sm text-dimmed tabular-nums">#{{ issue.id }}</span>
                <span class="min-w-0 flex-1 truncate"><DiscordText :text="issue.title" inline /></span>
                <span class="shrink-0 text-xs text-dimmed">{{ formatDate(issue.updated_at) }}</span>
              </NuxtLink>
            </li>
          </ul>
        </UCard>

        <UCard id="top-counters" class="scroll-mt-24">
          <template #header>
            <h2 class="font-semibold">Top counters</h2>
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
      </div>
    </template>
  </div>
</template>
