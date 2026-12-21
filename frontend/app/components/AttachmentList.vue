<script setup lang="ts">
import type { Attachment } from "~/utils/types";

// AttachmentList shows the files saved from a message: images as thumbnails, videos and audio with a player, and
// everything else as a download.
// base is where the files are, which differs for shared issues.
const props = withDefaults(defineProps<{ attachments: Attachment[]; base?: string }>(), { base: "/api/attachments" });

const url = (attachment: Attachment) => `${props.base}/${attachment.key}`;
const is = (attachment: Attachment, kind: string) => attachment.content_type.startsWith(`${kind}/`) && !attachment.content_type.includes("svg");

const images = computed(() => props.attachments.filter((a) => is(a, "image")));
const media = computed(() => props.attachments.filter((a) => is(a, "video") || is(a, "audio")));
const files = computed(() => props.attachments.filter((a) => !is(a, "image") && !is(a, "video") && !is(a, "audio")));
</script>

<template>
  <div v-if="attachments.length" class="mt-3 space-y-2">
    <div v-if="images.length" class="flex flex-wrap gap-2">
      <a
        v-for="image in images"
        :key="image.key"
        :href="url(image)"
        target="_blank"
        :title="image.filename"
        class="block overflow-hidden rounded-md border border-default"
      >
        <img :src="url(image)" :alt="image.filename" loading="lazy" class="max-h-40 max-w-60 object-cover" />
      </a>
    </div>
    <template v-for="item in media" :key="item.key">
      <video v-if="is(item, 'video')" :src="url(item)" controls preload="metadata" class="max-h-72 max-w-full rounded-md border border-default" />
      <div v-else class="flex flex-col gap-1">
        <span class="text-xs text-dimmed">{{ item.filename }}</span>
        <audio :src="url(item)" controls preload="metadata" class="max-w-full" />
      </div>
    </template>
    <div v-if="files.length" class="flex flex-wrap gap-2">
      <UButton
        v-for="file in files"
        :key="file.key"
        :to="url(file)"
        external
        download
        size="sm"
        color="neutral"
        variant="subtle"
        icon="i-lucide-file-down"
        :label="`${file.filename} · ${formatSize(file.size)}`"
      />
    </div>
  </div>
</template>
