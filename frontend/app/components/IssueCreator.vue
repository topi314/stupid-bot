<script setup lang="ts">
import type { Issue, Names } from "~/utils/types";

// IssueCreator shows who created an issue: the AI agent that did, or the Discord user.
defineProps<{ issue: Issue; names?: Names }>();
</script>

<template>
  <span v-if="issue.created_by_agent" class="flex items-center gap-1" :title="issue.created_by ? `For ${userLabel(names, issue.created_by)}` : undefined">
    <UIcon name="i-lucide-bot" />{{ issue.created_by_agent }}
  </span>
  <span v-else-if="issue.created_by" class="flex items-center gap-1">
    <UAvatar v-if="userAvatar(names, issue.created_by)" :src="userAvatar(names, issue.created_by)" size="3xs" />
    <UIcon v-else name="i-lucide-user" />
    {{ userLabel(names, issue.created_by) }}
  </span>
</template>
