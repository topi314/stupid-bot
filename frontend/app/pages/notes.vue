<script setup lang="ts">
import type { Note, NotesResponse } from "~/utils/types";

const { run, pending } = useApiAction();
const {
  data,
  status,
  error,
  refresh: refreshNotes,
} = useFetch<NotesResponse>("/api/notes", {
  lazy: true,
  server: false,
});

const notes = computed<Note[]>({
  get: () => data.value?.notes ?? [],
  set: (value) => {
    if (data.value) {
      // useFetch data only updates the page when it is replaced as a whole.
      data.value = { ...data.value, notes: value };
    }
  },
});
const names = computed(() => data.value?.names);
const { refreshNames, pending: refreshing } = useRefreshNames();
async function refreshAll() {
  if (await refreshNames()) {
    await refreshNotes();
  }
}

// Servers the bot couldn't name, which logging in with Discord fixes.
const unnamedServers = computed(() => new Set(notes.value.map((note) => note.guild_id).filter((id): id is string => !!id && !names.value?.guilds[id])).size);

// Filters and sorting, kept in the URL so filtered pages can be linked to. "all" shows everything, "none" the notes
// without that ID, like the ones made on the website.
const search = useQueryRef<string>("q", "");
const guild = useQueryRef<string>("server", "all");
const channel = useQueryRef<string>("channel", "all");
const user = useQueryRef<string>("user", "all");
const sort = useQueryRef<"name" | "newest" | "oldest">("sort", "name");

const sortItems = [
  { label: "Name", value: "name", icon: "i-lucide-arrow-down-a-z" },
  { label: "Newest", value: "newest", icon: "i-lucide-arrow-down-wide-narrow" },
  { label: "Oldest", value: "oldest", icon: "i-lucide-arrow-up-narrow-wide" },
];

// distinct lists the IDs the notes have, with how many notes have each.
function distinct(values: (string | null)[]) {
  const counts = new Map<string, number>();
  for (const value of values) {
    counts.set(value ?? "none", (counts.get(value ?? "none") ?? 0) + 1);
  }
  return counts;
}

function filterItems(all: string, counts: Map<string, number>, label: (id: string) => string, none: string) {
  const items = [...counts.entries()]
    .map(([id, count]) => ({
      label: `${id === "none" ? none : label(id)} (${count})`,
      value: id,
    }))
    .sort((a, b) => (a.value === "none" ? 1 : b.value === "none" ? -1 : a.label.localeCompare(b.label)));
  return [{ label: all, value: "all" }, ...items];
}

const guildItems = computed(() =>
  filterItems("All servers", distinct(notes.value.map((note) => note.guild_id)), (id) => guildLabel(names.value, id), "No server"),
);
// The channels follow the server filter, so only the server's channels are offered.
const channelItems = computed(() =>
  filterItems(
    "All channels",
    distinct(notes.value.filter((note) => guild.value === "all" || (note.guild_id ?? "none") === guild.value).map((note) => note.channel_id)),
    (id) => channelLabel(names.value, id),
    "No channel",
  ),
);
const userItems = computed(() => filterItems("All users", distinct(notes.value.map((note) => note.user_id)), (id) => userLabel(names.value, id), "No user"));

watch(guild, () => {
  channel.value = "all";
});

function matches(filter: string, value: string | null) {
  return filter === "all" || (value ?? "none") === filter;
}

const filtered = computed(() => {
  const query = search.value.trim().toLowerCase();
  const list = notes.value.filter(
    (note) =>
      matches(guild.value, note.guild_id) &&
      matches(channel.value, note.channel_id) &&
      matches(user.value, note.user_id) &&
      (!query ||
        note.name.toLowerCase().includes(query) ||
        note.content.toLowerCase().includes(query) ||
        (note.attachments ?? []).some((attachment) => attachment.filename.toLowerCase().includes(query))),
  );
  switch (sort.value) {
    case "newest":
      return list.sort((a, b) => b.created_at.localeCompare(a.created_at));
    case "oldest":
      return list.sort((a, b) => a.created_at.localeCompare(b.created_at));
    default:
      return list.sort((a, b) => a.name.localeCompare(b.name));
  }
});

const filtering = computed(() => guild.value !== "all" || channel.value !== "all" || user.value !== "all" || search.value.trim() !== "");
function clearFilters() {
  search.value = "";
  guild.value = "all";
  channel.value = "all";
  user.value = "all";
}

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
  notes.value = [...notes.value.filter((existing) => existing.id !== note.id), note];
}

async function saveNote() {
  const body = { name: editorName.value.trim(), content: editorContent.value };
  const note = editing.value
    ? await run(
        () =>
          $fetch<Note>(`/api/notes/${editing.value!.id}`, {
            method: "PATCH",
            body,
          }),
        "Note saved",
      )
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
  toast.add({
    title: `Copied ${note.name}`,
    color: "success",
    icon: "i-lucide-copy",
  });
}
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">Notes</h1>
      <UButton icon="i-lucide-plus" label="New note" @click="openEditor(null)" />
    </div>

    <div class="mb-4 flex flex-wrap items-center gap-2">
      <UInput v-model="search" icon="i-lucide-search" placeholder="Search notes" class="min-w-48 flex-[2]" />
      <USelect v-model="guild" :items="guildItems" icon="i-lucide-server" class="min-w-40 flex-1" />
      <USelect v-model="channel" :items="channelItems" icon="i-lucide-hash" class="min-w-40 flex-1" />
      <USelect v-model="user" :items="userItems" icon="i-lucide-user" class="min-w-40 flex-1" />
      <USelect v-model="sort" :items="sortItems" icon="i-lucide-arrow-up-down" class="min-w-32 flex-1" />
      <UButton v-if="filtering" label="Clear" color="neutral" variant="ghost" icon="i-lucide-x" @click="clearFilters" />
    </div>

    <UAlert
      v-if="unnamedServers && data?.discord_login"
      class="mb-4"
      color="info"
      variant="subtle"
      icon="i-lucide-server"
      :title="`${unnamedServers} ${unnamedServers === 1 ? 'server shows its ID' : 'servers show their ID'}`"
      description="The bot isn't in your servers, so it reads their names from your Discord account. Servers you aren't in anymore stay as IDs."
      :actions="[{ label: 'Refresh names', icon: 'i-lucide-refresh-cw', loading: refreshing, onClick: refreshAll }]"
    />

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' && !data" class="space-y-3">
      <USkeleton v-for="i in 4" :key="i" class="h-24 w-full" />
    </div>
    <div v-else-if="!notes.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">No notes yet.</div>
    <div v-else class="space-y-3">
      <p class="text-sm text-dimmed">{{ filtered.length }} of {{ notes.length }} notes</p>
      <UCard v-for="note in filtered" :key="note.id" variant="subtle">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start">
          <div class="min-w-0 flex-1">
            <span class="font-semibold">{{ note.name }}</span>
            <div v-if="note.content" class="mt-1 line-clamp-6 break-words text-sm text-muted">
              <DiscordText :text="note.content" :names="names" />
            </div>
            <AttachmentList :attachments="note.attachments ?? []" />
            <div class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
              <span>{{ formatDate(note.created_at) }}</span>
              <button
                v-if="note.user_id"
                type="button"
                class="flex items-center gap-1 hover:text-default"
                title="Show this user's notes"
                @click="user = note.user_id"
              >
                <UAvatar v-if="userAvatar(names, note.user_id)" :src="userAvatar(names, note.user_id)" size="3xs" />
                <UIcon v-else name="i-lucide-user" />
                {{ userLabel(names, note.user_id) }}
              </button>
              <button
                v-if="note.guild_id"
                type="button"
                class="flex items-center gap-1 hover:text-default"
                title="Show this server's notes"
                @click="guild = note.guild_id"
              >
                <UIcon name="i-lucide-server" />{{ guildLabel(names, note.guild_id) }}
              </button>
              <button
                v-if="note.channel_id"
                type="button"
                class="flex items-center gap-1 hover:text-default"
                title="Show this channel's notes"
                @click="
                  guild = note.guild_id ?? 'none';
                  nextTick(() => (channel = note.channel_id!));
                "
              >
                <UIcon :name="note.guild_id ? 'i-lucide-hash' : 'i-lucide-message-circle'" />{{ channelLabel(names, note.channel_id).replace(/^#/, "") }}
              </button>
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
