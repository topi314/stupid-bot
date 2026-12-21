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

async function save(changes: { title?: string; description?: string }): Promise<boolean> {
  const current = issue.value;
  if (!current) {
    return false;
  }
  const body = { title: changes.title ?? current.title, description: changes.description ?? current.description, status: current.status };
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
const { pending, setStatus, deleteIssue, menuItems } = useIssueActions({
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
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <UIcon :name="issueStatus(issue.status).icon" class="size-5" :class="issueStatus(issue.status).iconClass" />
              <span class="text-lg text-dimmed">#{{ issue.id }}</span>
              <template v-if="editingTitle">
                <UInput
                  v-model="titleDraft"
                  :maxlength="200"
                  autofocus
                  class="min-w-0 flex-1"
                  @keydown.enter="titleDraft.trim() && saveTitle()"
                  @keydown.esc="editingTitle = false"
                />
                <UButton label="Save" size="sm" :loading="saving" :disabled="!titleDraft.trim()" @click="saveTitle" />
                <UButton label="Cancel" size="sm" color="neutral" variant="ghost" @click="editingTitle = false" />
              </template>
              <template v-else>
                <h1 class="text-xl font-semibold" :class="issue.status === 'closed' ? 'text-muted line-through' : ''">
                  <DiscordText :text="issue.title" :names="names" inline />
                </h1>
                <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" />
                <UBadge v-if="issue.share_code" label="Shared" icon="i-lucide-link" color="info" variant="subtle" />
                <UButton
                  size="xs"
                  color="neutral"
                  variant="ghost"
                  icon="i-lucide-pencil"
                  aria-label="Edit the title"
                  title="Edit the title"
                  @click="editTitle"
                />
              </template>
            </div>
            <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span>Opened {{ formatDate(issue.created_at) }}</span>
              <span>· Updated {{ formatDate(issue.updated_at) }}</span>
              <span v-if="issue.closed_at">· Closed {{ formatDate(issue.closed_at) }}</span>
              <span v-if="issue.created_by" class="flex items-center gap-1">
                <UAvatar v-if="userAvatar(names, issue.created_by)" :src="userAvatar(names, issue.created_by)" size="3xs" />
                <UIcon v-else name="i-lucide-user" />
                {{ userLabel(names, issue.created_by) }}
              </span>
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-1">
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
          <div class="flex items-center justify-between gap-2">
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
            aria-label="Edit the description"
            title="Edit the description"
            class="absolute end-0 top-0"
            @click="editDescription"
          />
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
