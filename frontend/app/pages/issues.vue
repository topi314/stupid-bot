<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import type { Attachment, Issue, IssuesResponse, IssueStatus } from "~/utils/types";

const { run, pending } = useApiAction();
const toast = useToast();
const { data, status, error } = useFetch<IssuesResponse>("/api/issues", { lazy: true, server: false });

const issues = computed<Issue[]>({
  get: () => data.value?.issues ?? [],
  set: (value) => {
    if (data.value) {
      // useFetch data only updates the page when it is replaced as a whole.
      data.value = { ...data.value, issues: value };
    }
  },
});
const names = computed(() => data.value?.names);

const statusOrder: Record<IssueStatus, number> = { in_progress: 0, open: 1, closed: 2 };
const sort = useQueryRef<"status" | "newest" | "oldest" | "updated" | "title">("sort", "status");
const sortItems = [
  { label: "Status", value: "status", icon: "i-lucide-list-checks" },
  { label: "Newest", value: "newest", icon: "i-lucide-arrow-down-wide-narrow" },
  { label: "Oldest", value: "oldest", icon: "i-lucide-arrow-up-narrow-wide" },
  { label: "Recently updated", value: "updated", icon: "i-lucide-clock" },
  { label: "Title", value: "title", icon: "i-lucide-arrow-down-a-z" },
];

const tabs = computed(() => [
  { label: "Active", value: "active", badge: issues.value.filter((issue) => issue.status !== "closed").length },
  ...issueStatuses.map((s) => ({ label: s.label, value: s.value, badge: issues.value.filter((issue) => issue.status === s.value).length })),
  { label: "All", value: "all", badge: issues.value.length },
]);
// The tab, search, sorting and the opened issue are kept in the URL, so the overview can link to them.
const tab = useQueryRef<string>("status", "active");
const search = useQueryRef<string>("q", "");
const opened = useQueryRef<string>("issue", "");

const filtered = computed(() => {
  const query = search.value.trim().toLowerCase().replace(/^#/, "");
  const list = issues.value.filter((issue) => {
    // The opened issue always shows, so a link to it works whatever the tab.
    if (String(issue.id) === opened.value) {
      return true;
    }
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

// Issues start collapsed. Clicking one shows its whole description, its files and its comments.
const expanded = ref(new Set<number>(opened.value ? [Number(opened.value)] : []));
function toggle(issue: Issue) {
  const next = new Set(expanded.value);
  if (next.has(issue.id)) {
    next.delete(issue.id);
    if (opened.value === String(issue.id)) {
      opened.value = "";
    }
  } else {
    next.add(issue.id);
    opened.value = String(issue.id);
  }
  expanded.value = next;
}

// preview is the description's first line, for collapsed issues.
function preview(issue: Issue): string {
  return (
    issue.description
      .split("\n")
      .find((line) => line.trim() && !line.startsWith("```"))
      ?.replace(/^(#{1,3}|-#|>+|[-*]|\d+\.)\s+/, "") ?? ""
  );
}

// The editor creates an issue when editing is null, and edits that issue otherwise.
const editorOpen = ref(false);
const editing = ref<Issue | null>(null);
const editorTitle = ref("");
const editorDescription = ref("");
const editorStatus = ref<IssueStatus>("open");
const editorFiles = ref<File[]>([]);
const valid = computed(() => editorTitle.value.trim().length > 0 && editorTitle.value.trim().length <= 200 && editorDescription.value.length <= 4000);

function openEditor(issue: Issue | null) {
  editing.value = issue;
  editorTitle.value = issue?.title ?? "";
  editorDescription.value = issue?.description ?? "";
  editorStatus.value = issue?.status ?? "open";
  editorFiles.value = [];
  editorOpen.value = true;
}

function replace(issue: Issue) {
  const index = issues.value.findIndex((existing) => existing.id === issue.id);
  issues.value = index === -1 ? [issue, ...issues.value] : issues.value.map((existing) => (existing.id === issue.id ? { ...existing, ...issue } : existing));
}

async function saveIssue() {
  const body = { title: editorTitle.value.trim(), description: editorDescription.value, status: editorStatus.value };
  const issue = editing.value
    ? await run(() => $fetch<Issue>(`/api/issues/${editing.value!.id}`, { method: "PATCH", body }), "Issue saved")
    : await run(() => $fetch<Issue>("/api/issues", { method: "POST", body }));
  if (!issue) {
    return;
  }
  if (editorFiles.value.length) {
    const form = new FormData();
    for (const file of editorFiles.value) {
      form.append("files", file);
    }
    const uploaded = await run(() => $fetch<Attachment[]>(`/api/issues/${issue.id}/attachments`, { method: "POST", body: form }));
    issue.attachments = [...(issue.attachments ?? []), ...(uploaded ?? [])];
  }
  if (!editing.value) {
    toast.add({ title: "Issue created", color: "success", icon: "i-lucide-check" });
  }
  replace(issue);
  editorOpen.value = false;
}

async function setStatus(issue: Issue, value: IssueStatus) {
  const updated = await run(() =>
    $fetch<Issue>(`/api/issues/${issue.id}`, { method: "PATCH", body: { title: issue.title, description: issue.description, status: value } }),
  );
  if (updated) {
    replace(updated);
  }
}

function shareURL(issue: Issue): string {
  return `${window.location.origin}/shared/issues/${issue.share_code}`;
}

async function copyShareLink(issue: Issue) {
  await navigator.clipboard.writeText(shareURL(issue));
  toast.add({ title: "Share link copied", description: "Anyone with it can see this issue, its comments and files.", color: "success", icon: "i-lucide-link" });
}

async function share(issue: Issue) {
  const updated = await run(() => $fetch<Issue>(`/api/issues/${issue.id}/share`, { method: "PUT" }));
  if (updated) {
    replace(updated);
    await copyShareLink(updated);
  }
}

async function unshare(issue: Issue) {
  const updated = await run(() => $fetch<Issue>(`/api/issues/${issue.id}/share`, { method: "DELETE" }), "The share link doesn't work anymore");
  if (updated) {
    replace(updated);
  }
}

function menuItems(issue: Issue): DropdownMenuItem[][] {
  const shareItems: DropdownMenuItem[] = issue.share_code
    ? [
        { label: "Copy share link", icon: "i-lucide-link", onSelect: () => copyShareLink(issue) },
        { label: "Stop sharing", icon: "i-lucide-link-2-off", onSelect: () => unshare(issue) },
      ]
    : [{ label: "Share with a link", icon: "i-lucide-link", onSelect: () => share(issue) }];
  return [
    issueStatuses
      .filter((s) => s.value !== issue.status)
      .map((s) => ({ label: `Mark ${s.label.toLowerCase()}`, icon: s.icon, onSelect: () => setStatus(issue, s.value) })),
    shareItems,
    [
      { label: "Edit", icon: "i-lucide-pencil", onSelect: () => openEditor(issue) },
      { label: "Delete", icon: "i-lucide-trash-2", color: "error", onSelect: () => (deleting.value = issue) },
    ],
  ];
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
      <UInput v-model="search" icon="i-lucide-search" placeholder="Search issues" class="min-w-48 flex-[2]" />
      <USelect v-model="sort" :items="sortItems" icon="i-lucide-arrow-up-down" class="min-w-40 flex-1" />
      <UButton v-if="search" label="Clear" color="neutral" variant="ghost" icon="i-lucide-x" @click="search = ''" />
    </div>

    <UTabs v-model="tab" :items="tabs" :content="false" variant="link" class="mb-4" />

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' && !data" class="space-y-3">
      <USkeleton v-for="i in 4" :key="i" class="h-16 w-full" />
    </div>
    <div v-else-if="!issues.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">No issues yet.</div>
    <div v-else class="space-y-2">
      <UCard v-for="issue in filtered" :key="issue.id" variant="subtle" :ui="{ body: 'p-0 sm:p-0' }">
        <div
          role="button"
          tabindex="0"
          :aria-expanded="expanded.has(issue.id)"
          class="flex items-start gap-3 px-4 py-3 sm:px-5"
          @click="toggle(issue)"
          @keydown.enter.self="toggle(issue)"
        >
          <UIcon :name="issueStatus(issue.status).icon" class="mt-1 size-5 shrink-0" :class="issueStatus(issue.status).iconClass" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span class="text-dimmed">#{{ issue.id }}</span>
              <span class="font-semibold" :class="issue.status === 'closed' ? 'text-muted line-through' : ''">
                <DiscordText :text="issue.title" :names="names" inline />
              </span>
              <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" size="sm" />
              <UBadge v-if="issue.share_code" label="Shared" icon="i-lucide-link" color="info" variant="subtle" size="sm" />
            </div>
            <p v-if="!expanded.has(issue.id) && preview(issue)" class="mt-0.5 truncate text-sm text-muted">
              <DiscordText :text="preview(issue)" :names="names" inline />
            </p>
            <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span>Opened {{ formatDate(issue.created_at) }}</span>
              <span v-if="issue.closed_at">· Closed {{ formatDate(issue.closed_at) }}</span>
              <span v-if="issue.created_by" class="flex items-center gap-1">
                <UAvatar v-if="userAvatar(names, issue.created_by)" :src="userAvatar(names, issue.created_by)" size="3xs" />
                <UIcon v-else name="i-lucide-user" />
                {{ userLabel(names, issue.created_by) }}
              </span>
              <span v-if="issue.comments" class="flex items-center gap-1"><UIcon name="i-lucide-message-square" />{{ issue.comments }}</span>
              <span v-if="issue.attachments?.length" class="flex items-center gap-1"><UIcon name="i-lucide-paperclip" />{{ issue.attachments.length }}</span>
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-1" @click.stop>
            <UButton
              v-if="issue.status !== 'closed'"
              size="sm"
              color="neutral"
              variant="ghost"
              icon="i-lucide-circle-check"
              label="Close"
              :disabled="pending"
              class="max-sm:hidden"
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
              class="max-sm:hidden"
              @click="setStatus(issue, 'open')"
            />
            <UDropdownMenu :items="menuItems(issue)">
              <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-ellipsis" aria-label="More" />
            </UDropdownMenu>
            <UIcon name="i-lucide-chevron-down" class="size-5 text-dimmed transition" :class="expanded.has(issue.id) ? 'rotate-180' : ''" />
          </div>
        </div>

        <div v-if="expanded.has(issue.id)" class="space-y-4 border-t border-default px-4 py-4 sm:px-5">
          <DiscordText v-if="issue.description" :text="issue.description" :names="names" class="text-sm" />
          <p v-else class="text-sm text-dimmed">No description.</p>
          <AttachmentList :attachments="issue.attachments ?? []" />
          <IssueComments :issue-id="issue.id" @count="(count) => replace({ ...issue, comments: count })" />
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
          <UFormField label="Description" :hint="`${editorDescription.length}/4000`" description="Discord markdown works.">
            <UTextarea v-model="editorDescription" class="w-full" :rows="6" autoresize :maxlength="4000" />
          </UFormField>
          <UFormField v-if="editing" label="Status">
            <USelect v-model="editorStatus" :items="issueStatuses.map((s) => ({ label: s.label, value: s.value }))" class="w-full" />
          </UFormField>
          <UFormField :label="editing ? 'Add files' : 'Files'" description="Up to 10 files, 100 MB each.">
            <UFileUpload v-model="editorFiles" multiple layout="list" label="Drop files here or click to pick" class="w-full" />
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
      description="This can't be undone, its comments and files go too. Closing keeps the issue around instead."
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
