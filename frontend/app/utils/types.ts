export interface BotInfo {
  id: string | null;
  name: string;
  avatar_url: string;
  connected: boolean;
  latency_ms: number;
  user_installs: number | null;
  commands: number;
  version: string;
  commit: string;
  go_version: string;
  started_at: string;
}

export interface Counter {
  id: number;
  count: number;
}

export interface Overview {
  bot: BotInfo;
  notes: number;
  counters: number;
  clicks: number;
  issues: Record<IssueStatus, number>;
  top_counters: Counter[];
}

export interface Note {
  id: number;
  name: string;
  content: string;
  guild_id: string | null;
  channel_id: string | null;
  user_id: string | null;
  created_at: string;
}

export type IssueStatus = "open" | "in_progress" | "closed";

export interface Issue {
  id: number;
  title: string;
  description: string;
  status: IssueStatus;
  created_by: string | null;
  created_at: string;
  updated_at: string;
  closed_at: string | null;
}
