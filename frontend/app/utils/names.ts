import type { Names } from "~/utils/types";

// The bot can't look up everything, since it is not in the servers it is used in. Unknown names fall back to the ID.

export function userLabel(names: Names | undefined, id: string): string {
  return names?.users[id]?.name ?? id;
}

export function userAvatar(names: Names | undefined, id: string): string | undefined {
  return names?.users[id]?.avatar_url || undefined;
}

export function channelLabel(names: Names | undefined, id: string): string {
  const channel = names?.channels[id];
  if (!channel) {
    return `#${id}`;
  }
  return channel.guild_id ? `#${channel.name}` : `DM with ${channel.name}`;
}

export function guildLabel(names: Names | undefined, id: string): string {
  return names?.guilds[id]?.name ?? id;
}

export type TextPart =
  | { kind: "text"; text: string }
  | { kind: "emoji"; name: string; url: string }
  | { kind: "user"; id: string }
  | { kind: "channel"; id: string };

// Custom emojis like <:name:id> or <a:name:id>, and user and channel mentions like <@id> or <#id>.
const tokenPattern = /<(a?):(\w+):(\d+)>|<@!?(\d+)>|<#(\d+)>/g;

// parseDiscordText splits text the way Discord shows it into text, custom emojis and mentions.
export function parseDiscordText(text: string): TextPart[] {
  const parts: TextPart[] = [];
  let last = 0;
  for (const match of text.matchAll(tokenPattern)) {
    if (match.index > last) {
      parts.push({ kind: "text", text: text.slice(last, match.index) });
    }
    const [, animated, name, emojiID, userID, channelID] = match;
    if (emojiID) {
      parts.push({ kind: "emoji", name: name!, url: `https://cdn.discordapp.com/emojis/${emojiID}.${animated ? "gif" : "webp"}?size=96` });
    } else if (userID) {
      parts.push({ kind: "user", id: userID });
    } else if (channelID) {
      parts.push({ kind: "channel", id: channelID });
    }
    last = match.index + match[0].length;
  }
  if (last < text.length) {
    parts.push({ kind: "text", text: text.slice(last) });
  }
  return parts;
}
