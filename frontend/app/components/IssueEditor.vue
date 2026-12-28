<script setup lang="ts">
import type { Attachment, CreatedIssue, Issue, IssueStatus } from "~/utils/types";

// IssueEditor creates an issue when issue is null, and edits it otherwise. Files picked in it are uploaded to it.
const props = defineProps<{ issue: Issue | null }>();
const open = defineModel<boolean>("open", { required: true });
const emit = defineEmits<{ saved: [issue: Issue] }>();

const { run, pending } = useApiAction();
const toast = useToast();

const title = ref("");
const description = ref("");
const status = ref<IssueStatus>("open");
const projects = ref<string[]>([]);
const labels = ref<string[]>([]);
const files = ref<File[]>([]);
// A new issue may leave its title empty: the AI names it, or its description's first line does.
const valid = computed(
  () =>
    (props.issue ? title.value.trim().length > 0 : title.value.trim().length > 0 || description.value.trim().length > 0) &&
    title.value.trim().length <= 200 &&
    description.value.length <= 4000,
);

watch(open, (isOpen) => {
  if (isOpen) {
    title.value = props.issue?.title ?? "";
    description.value = props.issue?.description ?? "";
    status.value = props.issue?.status ?? "open";
    projects.value = [...(props.issue?.projects ?? [])];
    labels.value = [...(props.issue?.labels ?? [])];
    files.value = [];
    refreshProjects();
  }
});

const { projects: knownProjects, labels: knownLabels, ai, refresh: refreshProjects } = useProjects();
// The pickers offer the projects and labels issues have, and the ones this issue has even when they are new.
const projectItems = computed(() => [...new Set([...knownProjects.value, ...projects.value])]);
const labelItems = computed(() => [...new Set([...knownLabels.value, ...labels.value])]);

async function save() {
  const body = { title: title.value.trim(), description: description.value, status: status.value, projects: projects.value, labels: labels.value };
  const issue = props.issue
    ? await run(() => $fetch<Issue>(`/api/issues/${props.issue!.id}`, { method: "PATCH", body }))
    : await run(() => $fetch<CreatedIssue>("/api/issues", { method: "POST", body }));
  if (!issue) {
    return;
  }
  const summary = aiSummary((issue as Partial<CreatedIssue>).ai);
  const saved: Issue = { ...(props.issue ?? {}), ...issue };
  if (files.value.length) {
    const form = new FormData();
    for (const file of files.value) {
      form.append("files", file);
    }
    const uploaded = await run(() => $fetch<Attachment[]>(`/api/issues/${issue.id}/attachments`, { method: "POST", body: form }));
    saved.attachments = [...(props.issue?.attachments ?? []), ...(uploaded ?? [])];
  }
  toast.add({ title: props.issue ? "Issue saved" : "Issue created", description: summary || undefined, color: "success", icon: "i-lucide-check" });
  refreshProjects();
  emit("saved", saved);
  open.value = false;
}
</script>

<template>
  <UModal v-model:open="open" :title="issue ? `Edit #${issue.id}` : 'New issue'">
    <template #body>
      <div class="space-y-4">
        <UFormField label="Title" :hint="`${title.length}/200`">
          <UInput
            v-model="title"
            class="w-full"
            :maxlength="200"
            autofocus
            :placeholder="issue ? undefined : ai ? 'Leave empty and the AI names it' : 'Leave empty to use the first line'"
          />
        </UFormField>
        <UFormField
          label="Description"
          :hint="`${description.length}/4000`"
          :description="!issue && ai ? 'Discord markdown works. The AI touches it up, the original is kept.' : 'Discord markdown works.'"
        >
          <UTextarea v-model="description" class="w-full" :rows="6" autoresize :maxlength="4000" />
        </UFormField>
        <div class="grid gap-4 sm:grid-cols-2">
          <UFormField label="Projects" description="Pick projects or type a new one.">
            <UInputMenu
              v-model="projects"
              :items="projectItems"
              multiple
              create-item
              placeholder="Add projects"
              icon="i-lucide-tag"
              class="w-full"
              @create="(project: string) => (projects = addTag(projects, project))"
            >
              <template #tags-item-text="{ item }">
                <span class="inline-flex items-center gap-1.5" :style="projectStyle(String(item))">
                  <span class="project-badge-dot size-1.5 shrink-0 rounded-full" />{{ item }}
                </span>
              </template>
            </UInputMenu>
          </UFormField>
          <UFormField label="Labels" description="What kind of issue it is, like bug or feature.">
            <UInputMenu
              v-model="labels"
              :items="labelItems"
              multiple
              create-item
              placeholder="Add labels"
              icon="i-lucide-shapes"
              class="w-full"
              @create="(label: string) => (labels = addTag(labels, label))"
            >
              <template #tags-item-text="{ item }">
                <span class="inline-flex items-center gap-1.5" :style="projectStyle(String(item))">
                  <span class="project-badge-dot size-1.5 shrink-0 rounded-full" />{{ item }}
                </span>
              </template>
            </UInputMenu>
          </UFormField>
        </div>
        <UFormField v-if="issue" label="Status">
          <USelect v-model="status" :items="issueStatuses.map((s) => ({ label: s.label, value: s.value }))" class="w-full" />
        </UFormField>
        <UFormField :label="issue ? 'Add files' : 'Files'" description="Up to 10 files, 100 MB each.">
          <UFileUpload v-model="files" multiple layout="list" label="Drop files here or click to pick" class="w-full" />
        </UFormField>
      </div>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancel" color="neutral" variant="ghost" @click="open = false" />
        <UButton :label="issue ? 'Save' : 'Create'" :loading="pending" :disabled="!valid" @click="save" />
      </div>
    </template>
  </UModal>
</template>
