<script setup lang="ts">
import type { Issue, IssuesResponse, IssueStatus } from "~/utils/types";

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
// The project and label filters, "*" for every one and "-" for issues without any.
const project = useQueryRef<string>("project", "*");
const label = useQueryRef<string>("label", "*");

// The filter offers the projects the issues have, the most used first.
const projectItems = computed(() => {
  const counts = new Map<string, number>();
  for (const issue of issues.value) {
    for (const p of issue.projects ?? []) {
      counts.set(p, (counts.get(p) ?? 0) + 1);
    }
  }
  const sorted = [...counts].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  const none = issues.value.filter((issue) => !issue.projects?.length).length;
  return [{ label: "All projects", value: "*" }, { label: `No project (${none})`, value: "-" }, ...sorted.map(([p, count]) => ({ label: `${p} (${count})`, value: p }))];
});

const labelItems = computed(() => {
  const counts = new Map<string, number>();
  for (const issue of issues.value) {
    for (const l of issue.labels ?? []) {
      counts.set(l, (counts.get(l) ?? 0) + 1);
    }
  }
  const sorted = [...counts].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  const none = issues.value.filter((issue) => !issue.labels?.length).length;
  return [{ label: "All labels", value: "*" }, { label: `No labels (${none})`, value: "-" }, ...sorted.map(([l, count]) => ({ label: `${l} (${count})`, value: l }))];
});

function hasLabel(issue: Issue, name: string): boolean {
  if (name === "-") {
    return !issue.labels?.length;
  }
  return (issue.labels ?? []).some((l) => l.toLowerCase() === name.toLowerCase());
}

function inProject(issue: Issue, name: string): boolean {
  if (name === "-") {
    return !issue.projects?.length;
  }
  return (issue.projects ?? []).some((p) => p.toLowerCase() === name.toLowerCase());
}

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
    if (project.value !== "*" && !inProject(issue, project.value)) {
      return false;
    }
    if (label.value !== "*" && !hasLabel(issue, label.value)) {
      return false;
    }
    return (
      !query ||
      String(issue.id) === query ||
      issue.title.toLowerCase().includes(query) ||
      issue.description.toLowerCase().includes(query) ||
      (issue.projects ?? []).some((p) => p.toLowerCase().includes(query)) ||
      (issue.labels ?? []).some((l) => l.toLowerCase().includes(query))
    );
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
function openEditor(issue: Issue | null) {
  editing.value = issue;
  editorOpen.value = true;
}

function replace(issue: Issue) {
  const index = issues.value.findIndex((existing) => existing.id === issue.id);
  issues.value = index === -1 ? [issue, ...issues.value] : issues.value.map((existing) => (existing.id === issue.id ? { ...existing, ...issue } : existing));
}

const deleting = ref<Issue | null>(null);
const { pending, setStatus, deleteIssue, menuItems } = useIssueActions({
  updated: replace,
  edit: (issue) => openEditor(issue),
  remove: (issue) => (deleting.value = issue),
});

async function confirmDelete() {
  const issue = deleting.value;
  if (issue && (await deleteIssue(issue))) {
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
      <USelect v-model="project" :items="projectItems" icon="i-lucide-tag" class="min-w-40 flex-1" />
      <USelect v-model="label" :items="labelItems" icon="i-lucide-shapes" class="min-w-40 flex-1" />
      <USelect v-model="sort" :items="sortItems" icon="i-lucide-arrow-up-down" class="min-w-40 flex-1" />
      <UButton
        v-if="search || project !== '*' || label !== '*'"
        label="Clear"
        color="neutral"
        variant="ghost"
        icon="i-lucide-x"
        @click="
          search = '';
          project = '*';
          label = '*';
        "
      />
    </div>

    <!-- On phones the tabs scroll sideways instead of cutting their labels short. -->
    <UTabs
      v-model="tab"
      :items="tabs"
      :content="false"
      variant="link"
      class="mb-4"
      :ui="{ list: 'overflow-x-auto overflow-y-hidden', trigger: 'shrink-0', label: 'overflow-visible text-clip' }"
    />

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
          <UIcon :name="issueStatus(issue.status).icon" class="mt-1.5 size-5 shrink-0" :class="issueStatus(issue.status).iconClass" />
          <div class="min-w-0 flex-1">
            <!-- The number, badges and actions share the top line, so the title gets the whole width on phones. -->
            <div class="flex items-center gap-2">
              <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
                <span class="text-dimmed">#{{ issue.id }}</span>
                <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" size="sm" />
                <UBadge v-if="issue.share_code" label="Shared" icon="i-lucide-link" color="info" variant="subtle" size="sm" />
              </div>
              <div class="-me-2 flex shrink-0 items-center" @click.stop>
                <UButton
                  size="sm"
                  color="neutral"
                  variant="ghost"
                  :icon="nextStep(issue).icon"
                  :label="nextStep(issue).label"
                  :disabled="pending"
                  class="max-sm:hidden"
                  @click="setStatus(issue, nextStep(issue).status)"
                />
                <UButton
                  size="sm"
                  color="neutral"
                  variant="ghost"
                  icon="i-lucide-maximize-2"
                  :to="`/issues/${issue.id}`"
                  aria-label="Open its page"
                  title="Open its page"
                />
                <UDropdownMenu :items="menuItems(issue)">
                  <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-ellipsis" aria-label="More" />
                </UDropdownMenu>
                <UIcon name="i-lucide-chevron-down" class="mx-1 size-5 text-dimmed transition" :class="expanded.has(issue.id) ? 'rotate-180' : ''" />
              </div>
            </div>
            <p class="font-semibold break-words" :class="issue.status === 'closed' ? 'text-muted line-through' : ''">
              <DiscordText :text="issue.title" :names="names" inline />
            </p>
            <div v-if="issue.projects?.length || issue.labels?.length" class="mt-1 flex flex-wrap gap-1">
              <button v-for="p in issue.projects" :key="p" type="button" :title="`Only show ${p}`" @click.stop="project = p">
                <ProjectBadge :project="p" />
              </button>
              <button v-for="l in issue.labels" :key="`label-${l}`" type="button" :title="`Only show ${l}`" @click.stop="label = l">
                <LabelBadge :label="l" />
              </button>
            </div>
            <p v-if="!expanded.has(issue.id) && preview(issue)" class="mt-1 truncate text-sm text-muted">
              <DiscordText :text="preview(issue)" :names="names" inline />
            </p>
            <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span class="whitespace-nowrap">Opened {{ formatDate(issue.created_at) }}</span>
              <span v-if="issue.closed_at" class="whitespace-nowrap">Closed {{ formatDate(issue.closed_at) }}</span>
              <a
                v-if="issue.source_url"
                :href="issue.source_url"
                target="_blank"
                rel="noopener"
                class="flex items-center gap-1 whitespace-nowrap hover:text-default"
                @click.stop
              >
                <UIcon name="i-lucide-message-square-share" />From a Discord message
              </a>
              <IssueCreator :issue="issue" :names="names" />
              <span v-if="issue.comments" class="flex items-center gap-1"><UIcon name="i-lucide-message-square" />{{ issue.comments }}</span>
              <span v-if="issue.attachments?.length" class="flex items-center gap-1"><UIcon name="i-lucide-paperclip" />{{ issue.attachments.length }}</span>
            </div>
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

    <IssueEditor v-model:open="editorOpen" :issue="editing" @saved="replace" />

    <UModal
      :open="!!deleting"
      :title="`Delete #${deleting?.id}?`"
      description="This can't be undone, its comments and files go too. Closing keeps the issue around instead."
      @update:open="(open) => !open && (deleting = null)"
    >
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Delete" color="error" :loading="pending" @click="confirmDelete" />
        </div>
      </template>
    </UModal>
  </div>
</template>
