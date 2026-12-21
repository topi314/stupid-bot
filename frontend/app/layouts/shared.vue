<template>
  <div class="flex min-h-screen flex-col">
    <header class="border-b border-default">
      <UContainer class="flex h-16 items-center gap-2">
        <UIcon name="i-lucide-cat" class="size-7 text-primary" />
        <span class="text-lg font-bold">stupid-bot</span>
      </UContainer>
    </header>
    <UMain class="flex-1">
      <UContainer class="py-8">
        <slot />
      </UContainer>
    </UMain>
  </div>
</template>
