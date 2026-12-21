<script setup lang="ts">
import type { Note } from "~/utils/types";

const { run, pending } = useApiAction();
const { data: notes, status, error } = useFetch<Note[]>("/api/notes", { lazy: true, server: false, default: () => [] });

const search = ref("");
const filtered = computed(() => {
  const query = search.value.trim().toLowerCase();
  return notes.value.filter((note) => !query || note.name.toLowerCase().includes(query) || note.content.toLowerCase().includes(query));
});

// The editor creates a note when editing is null, and edits that note otherwise.
const editorOpen = ref(false);
const editing = ref<Note | null>(null);
const editorName = ref("");
const editorContent = ref("");
const valid = computed(() => editorName.value.trim().length > 0 && editorName.value.trim().length <= 255 && editorContent.value.trim().length > 0);

function openEditor(note: Note | null) {
  editing.value = note;
  editorName.value = note?.name ?? "";
  editorContent.value = note?.content ?? "";
  editorOpen.value = true;
}

function replace(note: Note) {
  const others = notes.value.filter((existing) => existing.id !== note.id);
  notes.value = [...others, note].sort((a, b) => a.name.localeCompare(b.name));
}

async function saveNote() {
  const body = { name: editorName.value.trim(), content: editorContent.value };
  const note = editing.value
    ? await run(() => $fetch<Note>(`/api/notes/${editing.value!.id}`, { method: "PATCH", body }), "Note saved")
    : await run(() => $fetch<Note>("/api/notes", { method: "POST", body }), "Note created");
  if (note) {
    replace(note);
    editorOpen.value = false;
  }
}

const deleting = ref<Note | null>(null);
async function deleteNote() {
  const note = deleting.value;
  if (!note) {
    return;
  }
  const done = await run(() => $fetch(`/api/notes/${note.id}`, { method: "DELETE" }).then(() => true), "Note deleted");
  if (done) {
    notes.value = notes.value.filter((existing) => existing.id !== note.id);
    deleting.value = null;
  }
}

const toast = useToast();
async function copy(note: Note) {
  await navigator.clipboard.writeText(note.content);
  toast.add({ title: `Copied ${note.name}`, color: "success", icon: "i-lucide-copy" });
}
</script>

<template>
  <div>
    <div class="mb-6 flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
      <div>
        <h1 class="text-2xl font-semibold">Notes</h1>
        <p class="text-sm text-muted">Everything saved with <code>/notes create</code> or the Create Note commands. Send one with <code>/note</code>.</p>
      </div>
      <div class="flex gap-2">
        <UInput v-model="search" icon="i-lucide-search" placeholder="Search notes" />
        <UButton icon="i-lucide-plus" label="New note" @click="openEditor(null)" />
      </div>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending'" class="space-y-3">
      <USkeleton v-for="i in 4" :key="i" class="h-24 w-full" />
    </div>
    <div v-else-if="!notes.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">
      No notes yet. Create one here or with <code>/notes create</code>.
    </div>
    <div v-else class="space-y-3">
      <UCard v-for="note in filtered" :key="note.id" variant="subtle">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start">
          <div class="min-w-0 flex-1">
            <span class="font-semibold">{{ note.name }}</span>
            <p class="mt-1 line-clamp-4 whitespace-pre-wrap break-words text-sm text-muted">{{ note.content }}</p>
            <div class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span>{{ formatDate(note.created_at) }}</span>
              <span v-if="note.user_id" class="flex items-center gap-1"><UIcon name="i-lucide-user" />{{ note.user_id }}</span>
              <span v-if="note.guild_id" class="flex items-center gap-1"><UIcon name="i-lucide-server" />{{ note.guild_id }}</span>
              <span v-if="note.channel_id" class="flex items-center gap-1"><UIcon name="i-lucide-hash" />{{ note.channel_id }}</span>
            </div>
          </div>
          <div class="flex shrink-0 gap-1">
            <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-copy" aria-label="Copy" @click="copy(note)" />
            <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" aria-label="Edit" @click="openEditor(note)" />
            <UButton size="sm" color="error" variant="ghost" icon="i-lucide-trash-2" aria-label="Delete" @click="deleting = note" />
          </div>
        </div>
      </UCard>
      <p v-if="!filtered.length" class="text-muted">No notes match that.</p>
    </div>

    <UModal v-model:open="editorOpen" :title="editing ? `Edit ${editing.name}` : 'New note'">
      <template #body>
        <div class="space-y-4">
          <UFormField label="Name" description="What you type in /note to send it">
            <UInput v-model="editorName" class="w-full" :maxlength="255" autofocus />
          </UFormField>
          <UFormField label="Content" :hint="editorContent.length > 2000 ? 'Over 2000 characters, Discord gets it as a file' : `${editorContent.length}/2000`">
            <UTextarea v-model="editorContent" class="w-full" :rows="8" autoresize />
          </UFormField>
        </div>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="editorOpen = false" />
          <UButton :label="editing ? 'Save' : 'Create'" :loading="pending" :disabled="!valid" @click="saveNote" />
        </div>
      </template>
    </UModal>

    <UModal :open="!!deleting" :title="`Delete ${deleting?.name}?`" description="This can't be undone." @update:open="(open) => !open && (deleting = null)">
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Delete" color="error" :loading="pending" @click="deleteNote" />
        </div>
      </template>
    </UModal>
  </div>
</template>
