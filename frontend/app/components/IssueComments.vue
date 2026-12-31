<script setup lang="ts">
import type { Comment, CommentsResponse, Names } from "~/utils/types";

// IssueComments shows an issue's comments and lets you add some. A shared issue passes its comments in and its
// shareCode: anyone with the link can comment then, with a name if they like, but not delete comments.
const props = withDefaults(
  defineProps<{
    issueId: number;
    shareCode?: string;
    comments?: Comment[];
    names?: Names;
    attachmentBase?: string;
  }>(),
  { shareCode: undefined, comments: undefined, names: undefined, attachmentBase: "/api/attachments" },
);
const emit = defineEmits<{ count: [count: number] }>();

const { run, pending } = useApiAction();
const { data, status, error } = useFetch<CommentsResponse>(() => `/api/issues/${props.issueId}/comments`, {
  lazy: true,
  server: false,
  immediate: !props.comments,
});

// Comments added through a share link, whose comments came with the page.
const added = ref<Comment[]>([]);
const list = computed<Comment[]>(() => [...(props.comments ?? data.value?.comments ?? []), ...added.value]);
const shared = computed(() => !!props.shareCode);
const names = computed(() => props.names ?? data.value?.names);

const text = ref("");
// The name someone without a login gives, remembered for their next comment.
const name = useCookie<string>("comment_name", { default: () => "", maxAge: 60 * 60 * 24 * 365, sameSite: "lax" });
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
  if (shared.value) {
    form.append("name", name.value.trim());
  }
  for (const file of files.value) {
    form.append("files", file);
  }
  const url = shared.value ? `/api/shared/issues/${props.shareCode}/comments` : `/api/issues/${props.issueId}/comments`;
  const comment = await run(() => $fetch<Comment>(url, { method: "POST", body: form }));
  if (!comment) {
    return;
  }
  if (shared.value || !data.value) {
    added.value = [...added.value, comment];
  } else {
    // useFetch data only updates the page when it is replaced as a whole.
    data.value = { ...data.value, comments: [...data.value.comments, comment] };
  }
  text.value = "";
  files.value = [];
  emit("count", list.value.length);
}

// author is who wrote a comment: an AI agent, someone through a share link, a Discord user, or you on the website.
function author(comment: Comment): string {
  if (comment.via_bot) {
    return comment.author_name || "AI agent";
  }
  if (comment.via_share) {
    return comment.author_name || "Someone";
  }
  return comment.author_id ? userLabel(names.value, comment.author_id) : "Website";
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
          :src="comment.author_id && !comment.via_bot ? userAvatar(names, comment.author_id) : undefined"
          :icon="comment.via_bot ? 'i-lucide-bot' : comment.via_share ? 'i-lucide-link' : comment.author_id ? 'i-lucide-user' : 'i-lucide-globe'"
          size="sm"
          class="mt-0.5 shrink-0 max-sm:hidden"
        />
        <div class="min-w-0 flex-1 rounded-md border border-default bg-default/40 px-3 py-2">
          <div class="mb-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-dimmed">
            <span class="font-medium text-muted" :title="comment.via_bot && comment.author_id ? `For ${userLabel(names, comment.author_id)}` : undefined">{{ author(comment) }}</span>
            <UBadge v-if="comment.via_share" label="via share link" color="info" variant="subtle" size="sm" />
            <UBadge v-if="comment.via_bot" label="bot" icon="i-lucide-bot" color="primary" variant="subtle" size="sm" />
            <span class="whitespace-nowrap">{{ formatDate(comment.created_at) }}</span>
            <a
              v-if="comment.source_url"
              :href="comment.source_url"
              target="_blank"
              rel="noopener"
              class="flex items-center gap-1 whitespace-nowrap hover:text-default"
            >
              <UIcon name="i-lucide-message-square-share" />From a Discord message
            </a>
            <UButton
              v-if="!shared"
              size="xs"
              color="neutral"
              variant="ghost"
              icon="i-lucide-trash-2"
              aria-label="Delete comment"
              class="-my-1 ms-auto"
              @click="deleting = comment"
            />
          </div>
          <DiscordText v-if="comment.content" :text="comment.content" :names="names" class="text-sm" />
          <AttachmentList :attachments="comment.attachments ?? []" :base="attachmentBase" />
        </div>
      </li>
    </ul>

    <div class="space-y-2">
      <UInput v-if="shared" v-model="name" placeholder="Your name (optional)" :maxlength="50" icon="i-lucide-user" class="w-full sm:w-72" />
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
