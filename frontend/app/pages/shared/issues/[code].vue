<script setup lang="ts">
import type { SharedIssueResponse } from "~/utils/types";

// A shared issue, which anyone with the link can see without logging in. It is read-only.
definePageMeta({ layout: "shared" });

const route = useRoute();
const code = computed(() => String(route.params.code));
const { data, status, error } = useFetch<SharedIssueResponse>(() => `/api/shared/issues/${code.value}`, { lazy: true, server: false });

const issue = computed(() => data.value?.issue);
const names = computed(() => data.value?.names);
const attachmentBase = computed(() => `/api/shared/issues/${code.value}/attachments`);

useHead({ title: () => (issue.value ? `#${issue.value.id} ${plainText(issue.value.title)} · stupid-bot` : "stupid-bot") });
</script>

<template>
  <div class="mx-auto max-w-3xl">
    <UAlert
      v-if="error"
      color="error"
      variant="subtle"
      icon="i-lucide-link-2-off"
      :title="errorMessage(error)"
      description="The issue isn't shared anymore, or the link is wrong."
    />
    <USkeleton v-else-if="status === 'pending' && !data" class="h-40 w-full" />
    <UCard v-else-if="issue">
      <template #header>
        <div class="flex flex-wrap items-center gap-2">
          <UIcon :name="issueStatus(issue.status).icon" class="size-5" :class="issueStatus(issue.status).iconClass" />
          <span class="text-dimmed">#{{ issue.id }}</span>
          <h1 class="text-xl font-semibold"><DiscordText :text="issue.title" :names="names" inline /></h1>
          <UBadge :label="issueStatus(issue.status).label" :color="issueStatus(issue.status).color" variant="subtle" size="sm" />
        </div>
        <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dimmed">
          <span>Opened {{ formatDate(issue.created_at) }}</span>
          <span v-if="issue.closed_at">· Closed {{ formatDate(issue.closed_at) }}</span>
          <span v-if="issue.created_by" class="flex items-center gap-1">
            <UAvatar v-if="userAvatar(names, issue.created_by)" :src="userAvatar(names, issue.created_by)" size="3xs" />
            <UIcon v-else name="i-lucide-user" />
            {{ userLabel(names, issue.created_by) }}
          </span>
        </div>
      </template>
      <div class="space-y-4">
        <DiscordText v-if="issue.description" :text="issue.description" :names="names" class="text-sm" />
        <p v-else class="text-sm text-dimmed">No description.</p>
        <UButton v-if="issue.preview_url" :to="issue.preview_url" target="_blank" label="Try the preview" icon="i-lucide-monitor-play" size="sm" />
        <AttachmentList :attachments="issue.attachments ?? []" :base="attachmentBase" />
        <IssueComments :issue-id="issue.id" :share-code="code" :comments="data!.comments" :names="names" :attachment-base="attachmentBase" />
      </div>
    </UCard>
  </div>
</template>
