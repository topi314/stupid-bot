<script setup lang="ts">
import type { Comment, CommentsResponse, Names } from "~/utils/types";

// IssueComments shows an issue's comments and lets you add some. readonly is for shared issues, which pass their
// comments in and get no form.
const props = withDefaults(
  defineProps<{
    issueId: number;
    readonly?: boolean;
    comments?: Comment[];
    names?: Names;
    attachmentBase?: string;
  }>(),
  { readonly: false, comments: undefined, names: undefined, attachmentBase: "/api/attachments" },
);
const emit = defineEmits<{ count: [count: number] }>();

const { run, pending } = useApiAction();
const { data, status, error } = useFetch<CommentsResponse>(() => `/api/issues/${props.issueId}/comments`, {
  lazy: true,
  server: false,
  immediate: !props.comments,
});

const list = computed<Comment[]>(() => props.comments ?? data.value?.comments ?? []);
const names = computed(() => props.names ?? data.value?.names);

const text = ref("");
const files = ref<File[]>([]);
const picker = ref<HTMLInputElement>();
function pick() {
  files.value = [...files.value, ...Array.from(picker.value?.files ?? [])];
  // The same file can be picked again after removing it.
  picker.value!.value = "";
}
const canSend = computed(() => text.value.trim() !== "" || files.value.length > 0);

async function addComment() {
  const form = new FormData();
  form.append("content", text.value);
  for (const file of files.value) {
    form.append("files", file);
  }
  const comment = await run(() => $fetch<Comment>(`/api/issues/${props.issueId}/comments`, { method: "POST", body: form }));
  if (comment && data.value) {
    // useFetch data only updates the page when it is replaced as a whole.
    data.value = { ...data.value, comments: [...data.value.comments, comment] };
    text.value = "";
    files.value = [];
    emit("count", data.value.comments.length);
  }
}

const deleting = ref<Comment | null>(null);
async function deleteComment() {
  const comment = deleting.value;
  if (!comment || !data.value) {
    return;
  }
  const done = await run(() => $fetch(`/api/issues/${props.issueId}/comments/${comment.id}`, { method: "DELETE" }).then(() => true), "Comment deleted");
  if (done) {
    data.value = { ...data.value, comments: data.value.comments.filter((existing) => existing.id !== comment.id) };
    deleting.value = null;
    emit("count", data.value.comments.length);
  }
}
</script>

<template>
  <div class="space-y-3">
    <h3 class="text-sm font-semibold text-muted">Comments</h3>
    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <USkeleton v-else-if="status === 'pending' && !comments" class="h-16 w-full" />
    <p v-else-if="!list.length" class="text-sm text-dimmed">No comments yet.</p>
    <ul v-else class="space-y-3">
      <li v-for="comment in list" :key="comment.id" class="flex gap-3">
        <UAvatar
          :src="comment.author_id ? userAvatar(names, comment.author_id) : undefined"
          :icon="comment.author_id ? 'i-lucide-user' : 'i-lucide-globe'"
          size="sm"
          class="mt-0.5 shrink-0"
        />
        <div class="min-w-0 flex-1 rounded-md border border-default bg-default/40 px-3 py-2">
          <div class="mb-1 flex items-center gap-2 text-xs text-dimmed">
            <span class="font-medium text-muted">{{ comment.author_id ? userLabel(names, comment.author_id) : "Website" }}</span>
            <span>{{ formatDate(comment.created_at) }}</span>
            <UButton
              v-if="!readonly"
              size="xs"
              color="neutral"
              variant="ghost"
              icon="i-lucide-trash-2"
              aria-label="Delete comment"
              class="ms-auto"
              @click="deleting = comment"
            />
          </div>
          <DiscordText v-if="comment.content" :text="comment.content" :names="names" class="text-sm" />
          <AttachmentList :attachments="comment.attachments ?? []" :base="attachmentBase" />
        </div>
      </li>
    </ul>

    <div v-if="!readonly" class="space-y-2">
      <UTextarea v-model="text" placeholder="Add a comment, Discord markdown works" :rows="2" autoresize :maxlength="4000" class="w-full" />
      <div class="flex flex-wrap items-start gap-2">
        <input ref="picker" type="file" multiple class="hidden" @change="pick" />
        <UButton icon="i-lucide-paperclip" label="Attach files" color="neutral" variant="subtle" @click="picker?.click()" />
        <div class="flex min-w-0 flex-1 flex-wrap gap-1">
          <UBadge v-for="(file, i) in files" :key="i" color="neutral" variant="subtle" class="max-w-full gap-1">
            <span class="truncate">{{ file.name }} · {{ formatSize(file.size) }}</span>
            <UButton
              size="xs"
              color="neutral"
              variant="link"
              icon="i-lucide-x"
              :aria-label="`Remove ${file.name}`"
              class="p-0"
              @click="files = files.filter((_, j) => j !== i)"
            />
          </UBadge>
        </div>
        <UButton label="Comment" icon="i-lucide-send" :loading="pending" :disabled="!canSend" @click="addComment" />
      </div>
    </div>

    <UModal :open="!!deleting" title="Delete this comment?" description="This can't be undone." @update:open="(open) => !open && (deleting = null)">
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Delete" color="error" :loading="pending" @click="deleteComment" />
        </div>
      </template>
    </UModal>
  </div>
</template>
