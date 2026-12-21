<script lang="ts">
import { h, type PropType, type VNode, type VNodeChild } from "vue";
import type { Block, Inline } from "~/utils/markdown";
import type { Names } from "~/utils/types";

// DiscordText shows text the way Discord does: its markdown, custom emojis, mentions and timestamps. inline leaves out
// blocks like headings and lists, for titles.
export default defineComponent({
  props: {
    text: { type: String, required: true },
    names: { type: Object as PropType<Names>, default: undefined },
    inline: { type: Boolean, default: false },
  },
  setup(props) {
    // Emojis that can't be loaded, like ones that were deleted, show their name instead.
    const failed = ref(new Set<string>());

    const blocks = computed<Block[]>(() => (props.inline ? [{ kind: "paragraph", children: parseInline(props.text) }] : parseMarkdown(props.text)));

    // Like Discord, text of nothing but a few emojis shows them big.
    const jumbo = computed(() => {
      const [first, ...rest] = blocks.value;
      if (!first || rest.length || first.kind !== "paragraph") {
        return false;
      }
      const emojis = first.children.filter((part) => part.kind === "emoji").length;
      return emojis > 0 && emojis <= 27 && first.children.every((part) => part.kind === "emoji" || (part.kind === "text" && !part.text.trim()));
    });

    const mention = (label: string) => h("span", { class: "rounded bg-primary/15 px-0.5 font-medium text-primary" }, label);

    function renderInline(parts: Inline[]): VNodeChild[] {
      return parts.map((part): VNodeChild => {
        switch (part.kind) {
          case "text":
            return part.text;
          case "code":
            return h("code", { class: "rounded bg-elevated px-1 py-0.5 font-mono text-[0.85em]" }, part.text);
          case "strong":
            return h("strong", { class: "font-semibold text-highlighted" }, renderInline(part.children));
          case "em":
            return h("em", renderInline(part.children));
          case "underline":
            return h("span", { class: "underline" }, renderInline(part.children));
          case "strike":
            return h("s", renderInline(part.children));
          case "spoiler":
            return h(
              "span",
              {
                class:
                  "cursor-pointer rounded bg-accented px-0.5 text-transparent transition data-[revealed]:cursor-auto data-[revealed]:bg-elevated data-[revealed]:text-inherit",
                title: "Spoiler",
                onClick: (event: MouseEvent) => (event.currentTarget as HTMLElement).setAttribute("data-revealed", ""),
              },
              renderInline(part.children),
            );
          case "link":
            return h(
              "a",
              { href: part.url, target: "_blank", rel: "noopener noreferrer nofollow", class: "text-primary hover:underline" },
              renderInline(part.children),
            );
          case "emoji":
            if (failed.value.has(part.url)) {
              return `:${part.name}:`;
            }
            return h("img", {
              src: part.url,
              alt: `:${part.name}:`,
              title: `:${part.name}:`,
              loading: "lazy",
              class: ["inline-block object-contain align-bottom", jumbo.value ? "size-12" : "size-[1.375em]"],
              onError: () => (failed.value = new Set(failed.value).add(part.url)),
            });
          case "user":
            return mention(`@${userLabel(props.names, part.id)}`);
          case "channel":
            return mention(channelLabel(props.names, part.id));
          case "role":
            return mention("@role");
          case "time":
            return h("span", { class: "rounded bg-elevated px-1", title: new Date(part.unix * 1000).toLocaleString() }, formatTimestamp(part.unix, part.style));
        }
      });
    }

    function renderBlock(block: Block): VNode {
      switch (block.kind) {
        case "paragraph":
          return h("p", { class: "whitespace-pre-wrap break-words" }, renderInline(block.children));
        case "heading":
          return h(
            `h${block.level + 2}`,
            { class: ["font-bold text-highlighted", ["text-xl", "text-lg", "text-base"][block.level - 1]] },
            renderInline(block.children),
          );
        case "subtext":
          return h("p", { class: "text-xs text-dimmed" }, renderInline(block.children));
        case "codeblock":
          return h("pre", { class: "overflow-x-auto rounded-md border border-default bg-elevated p-2 font-mono text-xs" }, h("code", block.text));
        case "quote":
          return h("blockquote", { class: "space-y-1 border-l-4 border-accented pl-3" }, block.children.map(renderBlock));
        case "list":
          return h(
            block.ordered ? "ol" : "ul",
            { class: ["space-y-0.5 pl-5", block.ordered ? "list-decimal" : "list-disc"], start: block.ordered ? block.start : undefined },
            block.items.map((item) => h("li", item.map(renderBlock))),
          );
      }
    }

    return () =>
      props.inline
        ? h("span", renderInline((blocks.value[0] as { children: Inline[] }).children))
        : h("div", { class: "space-y-1" }, blocks.value.map(renderBlock));
  },
});
</script>
