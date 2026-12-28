<script setup lang="ts">
// ProjectBadge shows a project in its own colour, the same one it has in Discord.
defineProps<{ project: string }>();
</script>

<template>
  <span class="project-badge inline-flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-xs font-medium" :style="projectStyle(project)">
    <span class="project-badge-dot size-1.5 shrink-0 rounded-full" />
    {{ project }}
  </span>
</template>
