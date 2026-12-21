// FailedRequest is what $fetch and useFetch have in common when a request fails. They use different error classes.
interface FailedRequest {
  data?: unknown;
  statusCode?: number;
}

function failedRequest(error: unknown): FailedRequest | undefined {
  return error instanceof Error ? (error as FailedRequest) : undefined;
}

// errorMessage is the message the bot sent with a failed request, or a generic one.
export function errorMessage(error: unknown): string {
  const failed = failedRequest(error);
  const message = (failed?.data as { error?: unknown } | undefined)?.error;
  if (typeof message === "string" && message) {
    return message;
  }
  if (failed?.statusCode === 502 || failed?.statusCode === 503 || failed?.statusCode === 504) {
    return "stupid-bot can't be reached right now, please try again later";
  }
  return "Something went wrong, please try again";
}

// formatUptime says how long ago something started in its two biggest units, like "3 days 4 hours".
export function formatUptime(since: string, now = Date.now()): string {
  let seconds = Math.max(0, Math.floor((now - new Date(since).getTime()) / 1000));
  const parts: string[] = [];
  for (const [unit, length] of [
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
  ] as const) {
    const count = Math.floor(seconds / length);
    seconds %= length;
    if (count > 0) parts.push(`${count} ${unit}${count === 1 ? "" : "s"}`);
  }
  return parts.slice(0, 2).join(" ") || "less than a minute";
}

export function formatDate(value: string): string {
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

export const issueStatuses = [
  { value: "open", label: "Open", color: "success", icon: "i-lucide-circle-dot", iconClass: "text-success" },
  { value: "in_progress", label: "In progress", color: "warning", icon: "i-lucide-loader", iconClass: "text-warning" },
  { value: "closed", label: "Closed", color: "secondary", icon: "i-lucide-circle-check", iconClass: "text-secondary" },
] as const;

export function issueStatus(value: string) {
  return issueStatuses.find((status) => status.value === value) ?? issueStatuses[0];
}

// formatSize formats a number of bytes like 1.4 MB.
export function formatSize(bytes: number): string {
  const units = ["B", "KB", "MB", "GB"];
  let size = bytes;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit++;
  }
  return `${unit === 0 ? size : size.toFixed(1)} ${units[unit]}`;
}

// loginURL starts a Discord login that comes back to path.
export function loginURL(path: string): string {
  return `/api/discord/login?rd=${encodeURIComponent(path)}`;
}
