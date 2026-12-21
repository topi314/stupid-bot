<script setup lang="ts">
import type { Issue, IssuesResponse, IssueStatus } from "~/utils/types";

const { run, pending } = useApiAction();
const { data, status, error } = useFetch<IssuesResponse>("/api/issues", {
  lazy: true,
  server: false,
});

const issues = computed<Issue[]>({
  get: () => data.value?.issues ?? [],
  set: (value) => {
    if (data.value) {
      data.value.issues = value;
    }
  },
});
const names = computed(() => data.value?.names);

const statusOrder: Record<IssueStatus, number> = {
  in_progress: 0,
  open: 1,
  closed: 2,
};
const sort = useQueryRef<"status" | "newest" | "oldest" | "updated" | "title">("sort", "status");
const sortItems = [
  { label: "Status", value: "status", icon: "i-lucide-list-checks" },
  { label: "Newest", value: "newest", icon: "i-lucide-arrow-down-wide-narrow" },
  { label: "Oldest", value: "oldest", icon: "i-lucide-arrow-up-narrow-wide" },
  { label: "Recently updated", value: "updated", icon: "i-lucide-clock" },
  { label: "Title", value: "title", icon: "i-lucide-arrow-down-a-z" },
];

const tabs = computed(() => [
  {
    label: "Active",
    value: "active",
    badge: issues.value.filter((issue) => issue.status !== "closed").length,
  },
  ...issueStatuses.map((s) => ({
    label: s.label,
    value: s.value,
    badge: issues.value.filter((issue) => issue.status === s.value).length,
  })),
  { label: "All", value: "all", badge: issues.value.length },
]);
// The tab, search and sorting are kept in the URL, so the overview can link to a filtered list.
const tab = useQueryRef<string>("status", "active");
const search = useQueryRef<string>("q", "");
const filtered = computed(() => {
  const query = search.value.trim().toLowerCase().replace(/^#/, "");
  const list = issues.value.filter((issue) => {
    if (tab.value === "active" ? issue.status === "closed" : tab.value !== "all" && issue.status !== tab.value) {
      return false;
    }
    return !query || String(issue.id) === query || issue.title.toLowerCase().includes(query) || issue.description.toLowerCase().includes(query);
  });
  switch (sort.value) {
    case "newest":
      return list.sort((a, b) => b.id - a.id);
    case "oldest":
      return list.sort((a, b) => a.id - b.id);
    case "updated":
      return list.sort((a, b) => b.updated_at.localeCompare(a.updated_at));
    case "title":
      return list.sort((a, b) => a.title.localeCompare(b.title));
    default:
      return list.sort((a, b) => statusOrder[a.status] - statusOrder[b.status] || b.id - a.id);
  }
});

// The editor creates an issue when editing is null, and edits that issue otherwise.
const editorOpen = ref(false);
const editing = ref<Issue | null>(null);
const editorTitle = ref("");
const editorDescription = ref("");
const editorStatus = ref<IssueStatus>("open");
const valid = computed(() => editorTitle.value.trim().length > 0 && editorTitle.value.trim().length <= 200 && editorDescription.value.length <= 4000);

function openEditor(issue: Issue | null) {
  editing.value = issue;
  editorTitle.value = issue?.title ?? "";
  editorDescription.value = issue?.description ?? "";
  editorStatus.value = issue?.status ?? "open";
  editorOpen.value = true;
}

function replace(issue: Issue) {
  const index = issues.value.findIndex((existing) => existing.id === issue.id);
  issues.value = index === -1 ? [issue, ...issues.value] : issues.value.map((existing) => (existing.id === issue.id ? issue : existing));
}

async function saveIssue() {
  const body = {
    title: editorTitle.value.trim(),
    description: editorDescription.value,
    status: editorStatus.value,
  };
  const issue = editing.value
    ? await run(
        () =>
          $fetch<Issue>(`/api/issues/${editing.value!.id}`, {
            method: "PATCH",
            body,
          }),
        "Issue saved",
      )
    : await run(() => $fetch<Issue>("/api/issues", { method: "POST", body }), "Issue created");
  if (issue) {
    replace(issue);
    editorOpen.value = false;
  }
}

async function setStatus(issue: Issue, value: IssueStatus) {
  const updated = await run(() =>
    $fetch<Issue>(`/api/issues/${issue.id}`, {
      method: "PATCH",
      body: {
        title: issue.title,
        description: issue.description,
        status: value,
      },
    }),
  );
  if (updated) {
    replace(updated);
  }
}

function statusItems(issue: Issue) {
  return issueStatuses
    .filter((s) => s.value !== issue.status)
    .map((s) => ({
      label: s.label,
      icon: s.icon,
      onSelect: () => setStatus(issue, s.value),
    }));
}

const deleting = ref<Issue | null>(null);
async function deleteIssue() {
  const issue = deleting.value;
  if (!issue) {
    return;
  }
  const done = await run(() => $fetch(`/api/issues/${issue.id}`, { method: "DELETE" }).then(() => true), "Issue deleted");
  if (done) {
    issues.value = issues.value.filter((existing) => existing.id !== issue.id);
    deleting.value = null;
  }
}
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">Issues</h1>
      <UButton icon="i-lucide-plus" label="New issue" @click="openEditor(null)" />
    </div>

    <div class="mb-4 flex flex-wrap items-center gap-2">
      <UInput v-model="search" icon="i-lucide-search" placeholder="Search issues" class="w-full sm:w-56" />
      <USelect v-model="sort" :items="sortItems" icon="i-lucide-arrow-up-down" class="w-full sm:w-48" />
      <UButton v-if="search" label="Clear" color="neutral" variant="ghost" icon="i-lucide-x" @click="search = ''" />
    </div>

    <UTabs v-model="tab" :items="tabs" :content="false" variant="link" class="mb-4" />

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' && !data" class="space-y-3">
      <USkeleton v-for="i in 4" :key="i" class="h-20 w-full" />
    </div>
    <div v-else-if="!issues.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">No issues yet.</div>
    <div v-else class="space-y-3">
      <UCard v-for="issue in filtered" :key="issue.id" variant="subtle">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start">
          <UIcon :name="issueStatus(issue.status).icon" class="mt-0.5 hidden size-5 shrink-0 sm:block" :class="issueStatus(issue.status).iconClass" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-dimmed">#{{ issue.id }}</span>
              <span class="font-semibold" :class="issue.status === 'closed' ? 'text-muted line-through' : ''"
                ><DiscordText :text="issue.title" :names="names"
              /></span>
              <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" size="sm" />
            </div>
            <p v-if="issue.description" class="mt-1 line-clamp-3 whitespace-pre-wrap break-words text-sm text-muted">
              <DiscordText :text="issue.description" :names="names" />
            </p>
            <AttachmentList :attachments="issue.attachments ?? []" />
            <div class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span>Opened {{ formatDate(issue.created_at) }}</span>
              <span v-if="issue.closed_at">· Closed {{ formatDate(issue.closed_at) }}</span>
              <span v-if="issue.created_by" class="flex items-center gap-1">
                <UAvatar v-if="userAvatar(names, issue.created_by)" :src="userAvatar(names, issue.created_by)" size="3xs" />
                <UIcon v-else name="i-lucide-user" />
                {{ userLabel(names, issue.created_by) }}
              </span>
            </div>
          </div>
          <div class="flex shrink-0 gap-1">
            <UButton
              v-if="issue.status !== 'closed'"
              size="sm"
              color="neutral"
              variant="ghost"
              icon="i-lucide-circle-check"
              label="Close"
              :disabled="pending"
              @click="setStatus(issue, 'closed')"
            />
            <UButton
              v-else
              size="sm"
              color="neutral"
              variant="ghost"
              icon="i-lucide-rotate-ccw"
              label="Reopen"
              :disabled="pending"
              @click="setStatus(issue, 'open')"
            />
            <UDropdownMenu :items="statusItems(issue)">
              <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-chevron-down" aria-label="Change status" />
            </UDropdownMenu>
            <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" aria-label="Edit" @click="openEditor(issue)" />
            <UButton size="sm" color="error" variant="ghost" icon="i-lucide-trash-2" aria-label="Delete" @click="deleting = issue" />
          </div>
        </div>
      </UCard>
      <p v-if="!filtered.length" class="text-muted">No issues match that.</p>
    </div>

    <UModal v-model:open="editorOpen" :title="editing ? `Edit #${editing.id}` : 'New issue'">
      <template #body>
        <div class="space-y-4">
          <UFormField label="Title" :hint="`${editorTitle.length}/200`">
            <UInput v-model="editorTitle" class="w-full" :maxlength="200" autofocus />
          </UFormField>
          <UFormField label="Description" :hint="`${editorDescription.length}/4000`">
            <UTextarea v-model="editorDescription" class="w-full" :rows="6" autoresize :maxlength="4000" />
          </UFormField>
          <UFormField v-if="editing" label="Status">
            <USelect v-model="editorStatus" :items="issueStatuses.map((s) => ({ label: s.label, value: s.value }))" class="w-full" />
          </UFormField>
        </div>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="editorOpen = false" />
          <UButton :label="editing ? 'Save' : 'Create'" :loading="pending" :disabled="!valid" @click="saveIssue" />
        </div>
      </template>
    </UModal>

    <UModal
      :open="!!deleting"
      :title="`Delete #${deleting?.id}?`"
      description="This can't be undone. Closing keeps the issue around instead."
      @update:open="(open) => !open && (deleting = null)"
    >
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Delete" color="error" :loading="pending" @click="deleteIssue" />
        </div>
      </template>
    </UModal>
  </div>
</template>
