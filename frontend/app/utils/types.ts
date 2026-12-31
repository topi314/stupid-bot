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
  source_url: string;
  go_version: string;
  started_at: string;
  discord_login: boolean;
}

export interface Counter {
  id: number;
  count: number;
}

export interface OpenIssue {
  id: number;
  title: string;
  status: IssueStatus;
  updated_at: string;
}

export interface Attachment {
  key: string;
  filename: string;
  content_type: string;
  size: number;
  width: number | null;
  height: number | null;
}

export interface Overview {
  bot: BotInfo;
  notes: number;
  counters: number;
  clicks: number;
  issues: Record<IssueStatus, number>;
  top_counters: Counter[];
  open_issues: OpenIssue[];
}

export interface Note {
  id: number;
  name: string;
  content: string;
  guild_id: string | null;
  channel_id: string | null;
  user_id: string | null;
  created_at: string;
  attachments: Attachment[] | null;
}

export type IssueStatus = "open" | "in_progress" | "closed";

export interface Issue {
  id: number;
  title: string;
  description: string;
  // original_description is the description as it was written, when the AI touched it up.
  original_description: string | null;
  status: IssueStatus;
  projects: string[];
  // labels are what kind of issue it is, like bug or feature.
  labels: string[];
  // source_url links to the Discord message the issue was made from.
  source_url: string | null;
  created_by: string | null;
  // created_by_agent is the AI agent that created the issue for created_by, like "Claude Code".
  created_by_agent: string | null;
  created_at: string;
  updated_at: string;
  closed_at: string | null;
  attachments: Attachment[] | null;
  comments: number;
  share_code: string | null;
  // preview_url is where the work on the issue can be tried out, like a dev server an agent made reachable.
  preview_url: string | null;
  // preview_share is the newest working preview share of the issue, which lets people without a login into its preview.
  preview_share?: PreviewShare;
}

// PreviewShare lets people without a login into a preview with its link.
export interface PreviewShare {
  id: number;
  url: string;
  // link is what to give people: the preview's link with the share's code.
  link: string;
  name: string;
  issue_id: number | null;
  created_by: string | null;
  created_at: string;
  expires_at: string | null;
  expired: boolean;
}

export interface PreviewSharesResponse {
  shares: PreviewShare[];
  // domains are where previews are, like stupid.topi.lol.
  domains: string[];
}

export interface Names {
  users: Record<string, { name: string; avatar_url: string }>;
  // guild_id is null for DMs, whose name is who they are with.
  channels: Record<string, { name: string; guild_id: string | null }>;
  guilds: Record<string, { name: string; icon_url: string }>;
}

export interface NotesResponse {
  notes: Note[];
  names: Names;
  discord_login: boolean;
}

export interface IssuesResponse {
  issues: Issue[];
  names: Names;
}

export interface Me {
  // auth is whether the website needs a login at all.
  auth: boolean;
  logged_in: boolean;
  id: string | null;
  name: string;
  avatar_url: string;
}

export interface Comment {
  id: number;
  content: string;
  author_id: string | null;
  author_name: string;
  via_share: boolean;
  // via_bot is whether a bot, like an AI agent through the MCP server, wrote it.
  via_bot: boolean;
  // source_url links to the Discord message the comment was made from.
  source_url: string | null;
  created_at: string;
  attachments: Attachment[] | null;
}

export interface CommentsResponse {
  comments: Comment[];
  names: Names;
}

export interface SharedIssueResponse {
  issue: Issue;
  comments: Comment[];
  names: Names;
}

export interface ProjectsResponse {
  // projects are the projects issues have, the most used first.
  projects: string[];
  labels: string[];
  // ai is whether the AI is set up, which names new issues and touches issues up.
  ai: boolean;
}

// IssueAI is what the AI did to a new issue.
export interface IssueAI {
  named: boolean;
  tagged: boolean;
  touched_up: boolean;
  failed: boolean;
}

export interface CreatedIssue extends Issue {
  ai: IssueAI;
}
