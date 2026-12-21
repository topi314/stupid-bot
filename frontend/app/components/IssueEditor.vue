<script setup lang="ts">
import type { Attachment, Issue, IssueStatus } from "~/utils/types";

// IssueEditor creates an issue when issue is null, and edits it otherwise. Files picked in it are uploaded to it.
const props = defineProps<{ issue: Issue | null }>();
const open = defineModel<boolean>("open", { required: true });
const emit = defineEmits<{ saved: [issue: Issue] }>();

const { run, pending } = useApiAction();
const toast = useToast();

const title = ref("");
const description = ref("");
const status = ref<IssueStatus>("open");
const files = ref<File[]>([]);
const valid = computed(() => title.value.trim().length > 0 && title.value.trim().length <= 200 && description.value.length <= 4000);

watch(open, (isOpen) => {
  if (isOpen) {
    title.value = props.issue?.title ?? "";
    description.value = props.issue?.description ?? "";
    status.value = props.issue?.status ?? "open";
    files.value = [];
  }
});

async function save() {
  const body = { title: title.value.trim(), description: description.value, status: status.value };
  const issue = props.issue
    ? await run(() => $fetch<Issue>(`/api/issues/${props.issue!.id}`, { method: "PATCH", body }))
    : await run(() => $fetch<Issue>("/api/issues", { method: "POST", body }));
  if (!issue) {
    return;
  }
  const saved: Issue = { ...(props.issue ?? {}), ...issue };
  if (files.value.length) {
    const form = new FormData();
    for (const file of files.value) {
      form.append("files", file);
    }
    const uploaded = await run(() => $fetch<Attachment[]>(`/api/issues/${issue.id}/attachments`, { method: "POST", body: form }));
    saved.attachments = [...(props.issue?.attachments ?? []), ...(uploaded ?? [])];
  }
  toast.add({ title: props.issue ? "Issue saved" : "Issue created", color: "success", icon: "i-lucide-check" });
  emit("saved", saved);
  open.value = false;
}
</script>

<template>
  <UModal v-model:open="open" :title="issue ? `Edit #${issue.id}` : 'New issue'">
    <template #body>
      <div class="space-y-4">
        <UFormField label="Title" :hint="`${title.length}/200`">
          <UInput v-model="title" class="w-full" :maxlength="200" autofocus />
        </UFormField>
        <UFormField label="Description" :hint="`${description.length}/4000`" description="Discord markdown works.">
          <UTextarea v-model="description" class="w-full" :rows="6" autoresize :maxlength="4000" />
        </UFormField>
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
