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
