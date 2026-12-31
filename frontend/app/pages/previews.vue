<script setup lang="ts">
import type { PreviewShare, PreviewSharesResponse } from "~/utils/types";

// Preview shares let people without a login into a preview, like a dev server an agent made reachable, with a link.
// Each has its own random code, so its link opens nothing else, and it can run out.

const { run, pending } = useApiAction();
const toast = useToast();
const { data, status, error } = useFetch<PreviewSharesResponse>("/api/preview-shares", { lazy: true, server: false });

const shares = computed<PreviewShare[]>({
  get: () => data.value?.shares ?? [],
  set: (value) => {
    if (data.value) {
      // useFetch data only updates the page when it is replaced as a whole.
      data.value = { ...data.value, shares: value };
    }
  },
});
const domains = computed(() => data.value?.domains ?? []);

const expiryItems = [
  { label: "For good", value: 0 },
  { label: "1 hour", value: 1 },
  { label: "1 day", value: 24 },
  { label: "1 week", value: 24 * 7 },
  { label: "30 days", value: 24 * 30 },
];

const creating = ref(false);
const url = ref("");
const name = ref("");
const expiresInHours = ref(24 * 7);

function openCreate() {
  url.value = "";
  name.value = "";
  expiresInHours.value = 24 * 7;
  creating.value = true;
}

async function copy(share: PreviewShare) {
  await navigator.clipboard.writeText(share.link);
  toast.add({
    title: "Preview link copied",
    description: "Anyone with it can try out the preview without logging in, until you stop sharing it.",
    color: "success",
    icon: "i-lucide-monitor-play",
  });
}

async function create() {
  const share = await run(() =>
    $fetch<PreviewShare>("/api/preview-shares", { method: "POST", body: { url: url.value.trim(), name: name.value.trim(), expires_in_hours: expiresInHours.value } }),
  );
  if (share) {
    shares.value = [share, ...shares.value];
    creating.value = false;
    await copy(share);
  }
}

const deleting = ref<PreviewShare | null>(null);
async function remove() {
  const share = deleting.value;
  if (!share) {
    return;
  }
  const done = await run(() => $fetch(`/api/preview-shares/${share.id}`, { method: "DELETE" }).then(() => true), "The preview link doesn't work anymore");
  if (done) {
    shares.value = shares.value.filter((existing) => existing.id !== share.id);
    deleting.value = null;
  }
}

function host(link: string) {
  try {
    return new URL(link).host;
  } catch {
    return link;
  }
}
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">Previews</h1>
      <UButton icon="i-lucide-plus" label="Share a preview" @click="openCreate" />
    </div>
    <p class="mb-4 text-sm text-muted">
      Previews are dev servers made reachable with <code>dev-expose</code>. You get into them by logging in, and a share's link lets anyone else in
      without a login, until you delete it or it runs out.
    </p>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' && !data" class="space-y-3">
      <USkeleton v-for="i in 3" :key="i" class="h-20 w-full" />
    </div>
    <div v-else-if="!shares.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">No preview is shared.</div>
    <div v-else class="space-y-3">
      <UCard v-for="share in shares" :key="share.id" variant="subtle" :class="share.expired ? 'opacity-60' : ''">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-semibold break-all">{{ share.name || host(share.url) }}</span>
              <UBadge v-if="share.expired" label="Ran out" color="neutral" variant="subtle" size="sm" />
            </div>
            <a :href="share.url" target="_blank" rel="noopener" class="mt-1 block text-sm break-all text-muted hover:text-default">{{ share.url }}</a>
            <div class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span>Shared {{ formatDate(share.created_at) }}</span>
              <span v-if="share.expires_at">{{ share.expired ? "Ran out" : "Runs out" }} {{ formatDate(share.expires_at) }}</span>
              <NuxtLink v-if="share.issue_id" :to="`/issues/${share.issue_id}`" class="flex items-center gap-1 hover:text-default">
                <UIcon name="i-lucide-circle-dot" />#{{ share.issue_id }}
              </NuxtLink>
            </div>
          </div>
          <div class="flex shrink-0 gap-1">
            <UButton v-if="!share.expired" size="sm" color="neutral" variant="ghost" icon="i-lucide-copy" label="Copy link" @click="copy(share)" />
            <UButton size="sm" color="error" variant="ghost" icon="i-lucide-trash-2" aria-label="Stop sharing" title="Stop sharing" @click="deleting = share" />
          </div>
        </div>
      </UCard>
    </div>

    <UModal v-model:open="creating" title="Share a preview">
      <template #body>
        <div class="space-y-4">
          <UFormField label="Preview" :description="domains.length ? `A link under ${domains.join(' or ')}` : undefined">
            <UInput v-model="url" class="w-full" placeholder="https://name.stupid.topi.lol" type="url" autofocus />
          </UFormField>
          <UFormField label="Name" description="What or who it is for, optional">
            <UInput v-model="name" class="w-full" :maxlength="200" />
          </UFormField>
          <UFormField label="Works for">
            <USelect v-model="expiresInHours" :items="expiryItems" class="w-full" />
          </UFormField>
        </div>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="creating = false" />
          <UButton label="Share and copy the link" :loading="pending" :disabled="!url.trim()" @click="create" />
        </div>
      </template>
    </UModal>

    <UModal
      :open="!!deleting"
      title="Stop sharing this preview?"
      description="Its link, and whoever came in with it, can't get in anymore."
      @update:open="(open) => !open && (deleting = null)"
    >
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Stop sharing" color="error" :loading="pending" @click="remove" />
        </div>
      </template>
    </UModal>
  </div>
</template>
