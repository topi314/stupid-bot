<script setup lang="ts">
// LabelBadge shows a label, what kind of issue it is, in its own colour. Labels are round, projects (ProjectBadge) square.
defineProps<{ label: string }>();
</script>

<template>
  <span class="project-badge inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium" :style="projectStyle(label)">
    {{ label }}
  </span>
</template>
