<script setup lang="ts">
import type { Names } from "~/utils/types";

// DiscordText shows text with its custom emojis as images and its mentions as names, like Discord does.
const props = defineProps<{ text: string; names?: Names }>();

const parts = computed(() => parseDiscordText(props.text));

// Emojis that can't be loaded, like ones that were deleted, show their name instead.
const failed = ref(new Set<string>());

// Like Discord, text of nothing but a few emojis shows them big.
const jumbo = computed(() => {
  const emojis = parts.value.filter((part) => part.kind === "emoji").length;
  return emojis > 0 && emojis <= 27 && parts.value.every((part) => part.kind === "emoji" || (part.kind === "text" && !part.text.trim()));
});
</script>

<template>
  <span>
    <template v-for="(part, i) in parts" :key="i">
      <template v-if="part.kind === 'text'">{{ part.text }}</template>
      <template v-else-if="part.kind === 'emoji' && failed.has(part.url)">:{{ part.name }}:</template>
      <img
        v-else-if="part.kind === 'emoji'"
        :src="part.url"
        :alt="`:${part.name}:`"
        :title="`:${part.name}:`"
        loading="lazy"
        class="inline-block object-contain align-bottom"
        :class="jumbo ? 'size-12' : 'size-[1.375em]'"
        @error="failed = new Set(failed).add(part.url)"
      />
      <span v-else-if="part.kind === 'user'" class="rounded bg-primary/15 px-0.5 font-medium text-primary">@{{ userLabel(names, part.id) }}</span>
      <span v-else-if="part.kind === 'channel'" class="rounded bg-primary/15 px-0.5 font-medium text-primary">{{ channelLabel(names, part.id) }}</span>
    </template>
  </span>
</template>
