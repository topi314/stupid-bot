<script setup lang="ts">
import type { Attachment, Issue, Names } from "~/utils/types";

// An issue on its own page, with its whole description, files and comments.
const route = useRoute();
const id = computed(() => Number(route.params.id));
const { data, status, error } = useFetch<{ issue: Issue; names: Names }>(() => `/api/issues/${id.value}`, { lazy: true, server: false });

const issue = computed(() => data.value?.issue);
const names = computed(() => data.value?.names);

// useFetch data only updates the page when it is replaced as a whole.
function replace(updated: Issue) {
  if (data.value) {
    data.value = { ...data.value, issue: { ...data.value.issue, ...updated } };
  }
}

// The title and the description are edited in place, like on GitHub.
const editingTitle = ref(false);
const editingDescription = ref(false);
const titleDraft = ref("");
const descriptionDraft = ref("");
const descriptionTab = ref("write");
// The description as it was written, when the AI touched it up.
const showOriginal = ref(false);

function editTitle() {
  titleDraft.value = issue.value?.title ?? "";
  editingTitle.value = true;
}

function editDescription() {
  descriptionDraft.value = issue.value?.description ?? "";
  descriptionTab.value = "write";
  editingDescription.value = true;
}

const { run, pending: saving } = useApiAction();

async function save(changes: { title?: string; description?: string; projects?: string[]; labels?: string[] }): Promise<boolean> {
  const current = issue.value;
  if (!current) {
    return false;
  }
  const body = {
    title: changes.title ?? current.title,
    description: changes.description ?? current.description,
    status: current.status,
    projects: changes.projects ?? current.projects,
    labels: changes.labels ?? current.labels,
  };
  const updated = await run(() => $fetch<Issue>(`/api/issues/${current.id}`, { method: "PATCH", body }));
  if (updated) {
    replace(updated);
  }
  return !!updated;
}

async function saveTitle() {
  if (await save({ title: titleDraft.value.trim() })) {
    editingTitle.value = false;
  }
}

async function saveDescription() {
  if (await save({ description: descriptionDraft.value })) {
    editingDescription.value = false;
  }
}

// Projects and labels are edited in place too, together.
const editingTags = ref(false);
const projectsDraft = ref<string[]>([]);
const labelsDraft = ref<string[]>([]);
const { projects: knownProjects, labels: knownLabels, refresh: refreshProjects } = useProjects();
const projectItems = computed(() => [...new Set([...knownProjects.value, ...projectsDraft.value])]);
const labelItems = computed(() => [...new Set([...knownLabels.value, ...labelsDraft.value])]);

function editTags() {
  projectsDraft.value = [...(issue.value?.projects ?? [])];
  labelsDraft.value = [...(issue.value?.labels ?? [])];
  editingTags.value = true;
}

async function saveTags() {
  if (await save({ projects: projectsDraft.value, labels: labelsDraft.value })) {
    editingTags.value = false;
    refreshProjects();
  }
}

// Files are added right away, without editing.
const picker = ref<HTMLInputElement>();
async function upload() {
  const files = Array.from(picker.value?.files ?? []);
  picker.value!.value = "";
  if (!files.length || !issue.value) {
    return;
  }
  const form = new FormData();
  for (const file of files) {
    form.append("files", file);
  }
  const current = issue.value;
  const uploaded = await run(() => $fetch<Attachment[]>(`/api/issues/${current.id}/attachments`, { method: "POST", body: form }), "Files added");
  if (uploaded) {
    replace({ ...current, attachments: [...(current.attachments ?? []), ...uploaded] });
  }
}

const deleting = ref(false);
const { pending, setStatus, deleteIssue, menuItems, ai, touchUp, touchingUp, restoreOriginal } = useIssueActions({
  updated: replace,
  edit: () => editDescription(),
  remove: () => (deleting.value = true),
});

async function confirmDelete() {
  if (issue.value && (await deleteIssue(issue.value))) {
    await navigateTo("/issues");
  }
}

useHead({ title: () => (issue.value ? `#${issue.value.id} ${plainText(issue.value.title)} · stupid-bot` : "stupid-bot") });
</script>

<template>
  <div class="space-y-4">
    <UButton to="/issues" label="Issues" icon="i-lucide-arrow-left" color="neutral" variant="ghost" size="sm" class="-ms-2.5" />

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <USkeleton v-else-if="status === 'pending' && !data" class="h-48 w-full" />
    <UCard v-else-if="issue">
      <template #header>
        <div class="space-y-2">
          <div class="flex items-center gap-2">
            <div class="flex min-w-0 flex-1 flex-wrap items-center gap-2">
              <UIcon :name="issueStatus(issue.status).icon" class="size-5 shrink-0" :class="issueStatus(issue.status).iconClass" />
              <span class="text-lg text-dimmed">#{{ issue.id }}</span>
              <!-- On phones the badges are under the title, the actions need the room here. -->
              <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" class="max-sm:hidden" />
              <UBadge v-if="issue.share_code" label="Shared" icon="i-lucide-link" color="info" variant="subtle" class="max-sm:hidden" />
            </div>
            <div class="flex shrink-0 items-center gap-1">
              <UButton
                v-if="ai"
                color="neutral"
                variant="ghost"
                icon="i-lucide-sparkles"
                aria-label="Touch up with AI"
                title="Let the AI touch up the title, description and projects. The original description is kept."
                :loading="touchingUp"
                @click="touchUp(issue)"
              />
              <UButton
                color="neutral"
                variant="subtle"
                :icon="nextStep(issue).icon"
                :label="nextStep(issue).label"
                :loading="pending"
                @click="setStatus(issue, nextStep(issue).status)"
              />
              <UDropdownMenu :items="menuItems(issue)">
                <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" aria-label="More" />
              </UDropdownMenu>
            </div>
          </div>

          <div v-if="editingTitle" class="flex flex-wrap items-center gap-2">
            <UInput
              v-model="titleDraft"
              :maxlength="200"
              autofocus
              class="min-w-0 flex-1 basis-60"
              @keydown.enter="titleDraft.trim() && saveTitle()"
              @keydown.esc="editingTitle = false"
            />
            <div class="flex gap-2">
              <UButton label="Save" size="sm" :loading="saving" :disabled="!titleDraft.trim()" @click="saveTitle" />
              <UButton label="Cancel" size="sm" color="neutral" variant="ghost" @click="editingTitle = false" />
            </div>
          </div>
          <div v-else class="flex items-start gap-1">
            <h1 class="min-w-0 text-xl font-semibold break-words" :class="issue.status === 'closed' ? 'text-muted line-through' : ''">
              <DiscordText :text="issue.title" :names="names" inline />
            </h1>
            <UButton
              size="xs"
              color="neutral"
              variant="ghost"
              icon="i-lucide-pencil"
              class="mt-0.5 shrink-0"
              aria-label="Edit the title"
              title="Edit the title"
              @click="editTitle"
            />
          </div>

          <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
            <span class="whitespace-nowrap">Opened {{ formatDate(issue.created_at) }}</span>
            <span class="whitespace-nowrap">Updated {{ formatDate(issue.updated_at) }}</span>
            <span v-if="issue.closed_at" class="whitespace-nowrap">Closed {{ formatDate(issue.closed_at) }}</span>
            <a v-if="issue.source_url" :href="issue.source_url" target="_blank" rel="noopener" class="flex items-center gap-1 whitespace-nowrap hover:text-default">
              <UIcon name="i-lucide-message-square-share" />From a Discord message
            </a>
            <a v-if="issue.preview_url" :href="issue.preview_url" target="_blank" rel="noopener" class="flex items-center gap-1 whitespace-nowrap text-primary hover:underline">
              <UIcon name="i-lucide-monitor-play" />Preview
            </a>
            <span v-if="issue.created_by" class="flex items-center gap-1">
              <UAvatar v-if="userAvatar(names, issue.created_by)" :src="userAvatar(names, issue.created_by)" size="3xs" />
              <UIcon v-else name="i-lucide-user" />
              {{ userLabel(names, issue.created_by) }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" size="sm" class="sm:hidden" />
            <UBadge v-if="issue.share_code" label="Shared" icon="i-lucide-link" color="info" variant="subtle" size="sm" class="sm:hidden" />
            <template v-if="editingTags">
              <div class="grid w-full gap-2 sm:grid-cols-2">
                <UInputMenu
                  v-model="projectsDraft"
                  :items="projectItems"
                  multiple
                  create-item
                  autofocus
                  placeholder="Add projects"
                  icon="i-lucide-tag"
                  size="sm"
                  class="w-full"
                  @create="(project: string) => (projectsDraft = addTag(projectsDraft, project))"
                >
                  <template #tags-item-text="{ item }">
                    <span class="inline-flex items-center gap-1.5" :style="projectStyle(String(item))">
                      <span class="project-badge-dot size-1.5 shrink-0 rounded-full" />{{ item }}
                    </span>
                  </template>
                </UInputMenu>
                <UInputMenu
                  v-model="labelsDraft"
                  :items="labelItems"
                  multiple
                  create-item
                  placeholder="Add labels"
                  icon="i-lucide-shapes"
                  size="sm"
                  class="w-full"
                  @create="(label: string) => (labelsDraft = addTag(labelsDraft, label))"
                >
                  <template #tags-item-text="{ item }">
                    <span class="inline-flex items-center gap-1.5" :style="projectStyle(String(item))">
                      <span class="project-badge-dot size-1.5 shrink-0 rounded-full" />{{ item }}
                    </span>
                  </template>
                </UInputMenu>
              </div>
              <div class="flex gap-2">
                <UButton label="Save" size="sm" :loading="saving" @click="saveTags" />
                <UButton label="Cancel" size="sm" color="neutral" variant="ghost" @click="editingTags = false" />
              </div>
            </template>
            <template v-else>
              <NuxtLink v-for="p in issue.projects" :key="p" :to="{ path: '/issues', query: { project: p } }" :title="`Issues in ${p}`">
                <ProjectBadge :project="p" />
              </NuxtLink>
              <NuxtLink v-for="l in issue.labels" :key="`label-${l}`" :to="{ path: '/issues', query: { label: l } }" :title="`Issues labelled ${l}`">
                <LabelBadge :label="l" />
              </NuxtLink>
              <UButton
                size="xs"
                color="neutral"
                variant="ghost"
                :icon="issue.projects?.length || issue.labels?.length ? 'i-lucide-pencil' : 'i-lucide-tag'"
                :label="issue.projects?.length || issue.labels?.length ? undefined : 'Add projects & labels'"
                aria-label="Edit the projects and labels"
                title="Edit the projects and labels"
                @click="editTags"
              />
            </template>
          </div>
        </div>
      </template>

      <div class="space-y-4">
        <div v-if="editingDescription" class="space-y-2">
          <UTabs
            v-model="descriptionTab"
            :items="[
              { label: 'Write', value: 'write', icon: 'i-lucide-pencil' },
              { label: 'Preview', value: 'preview', icon: 'i-lucide-eye' },
            ]"
            :content="false"
            variant="link"
            size="sm"
          />
          <UTextarea
            v-if="descriptionTab === 'write'"
            v-model="descriptionDraft"
            :rows="8"
            autoresize
            autofocus
            :maxlength="4000"
            placeholder="Describe the issue, Discord markdown works"
            class="w-full"
            @keydown.esc="editingDescription = false"
          />
          <div v-else class="min-h-32 rounded-md border border-default p-3 text-sm">
            <DiscordText v-if="descriptionDraft.trim()" :text="descriptionDraft" :names="names" />
            <p v-else class="text-dimmed">Nothing to preview.</p>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs text-dimmed">{{ descriptionDraft.length }}/4000</span>
            <div class="flex gap-2">
              <UButton label="Cancel" color="neutral" variant="ghost" @click="editingDescription = false" />
              <UButton label="Save" :loading="saving" @click="saveDescription" />
            </div>
          </div>
        </div>
        <div v-else class="group relative">
          <DiscordText v-if="issue.description" :text="issue.description" :names="names" class="pe-10 text-sm" />
          <p v-else class="text-sm text-dimmed">No description.</p>
          <UButton
            size="xs"
            color="neutral"
            variant="ghost"
            icon="i-lucide-pencil"
            class="absolute end-0 top-0"
            aria-label="Edit the description"
            title="Edit the description"
            @click="editDescription"
          />
        </div>
        <div v-if="issue.original_description !== null && !editingDescription">
          <UButton
            size="xs"
            color="neutral"
            variant="link"
            class="px-0"
            :icon="showOriginal ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
            :label="showOriginal ? 'Hide the original text' : 'The AI touched this up, show the original text'"
            @click="showOriginal = !showOriginal"
          />
          <div v-if="showOriginal" class="mt-2 space-y-2 rounded-md border border-dashed border-default p-3">
            <DiscordText v-if="issue.original_description" :text="issue.original_description" :names="names" class="text-sm text-muted" />
            <p v-else class="text-sm text-dimmed">It had no description.</p>
            <UButton
              size="xs"
              color="neutral"
              variant="subtle"
              icon="i-lucide-undo-2"
              label="Restore the original text"
              :loading="touchingUp"
              @click="
                restoreOriginal(issue);
                showOriginal = false;
              "
            />
          </div>
        </div>
        <AttachmentList :attachments="issue.attachments ?? []" />
        <div>
          <input ref="picker" type="file" multiple class="hidden" @change="upload" />
          <UButton icon="i-lucide-paperclip" label="Add files" color="neutral" variant="subtle" size="sm" :loading="saving" @click="picker?.click()" />
        </div>
        <IssueComments :issue-id="issue.id" @count="(count) => replace({ ...issue!, comments: count })" />
      </div>
    </UCard>

    <UModal
      :open="deleting"
      :title="`Delete #${issue?.id}?`"
      description="This can't be undone, its comments and files go too. Closing keeps the issue around instead."
      @update:open="(open) => (deleting = open)"
    >
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = false" />
          <UButton label="Delete" color="error" :loading="pending" @click="confirmDelete" />
        </div>
      </template>
    </UModal>
  </div>
</template>
