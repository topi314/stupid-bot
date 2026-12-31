import type { DropdownMenuItem } from "@nuxt/ui";
import type { Issue, IssueStatus, PreviewShare } from "~/utils/types";

// The next step for an issue, which its main button suggests: open → in progress → closed, and closed issues reopen.
const nextSteps: Record<IssueStatus, { status: IssueStatus; label: string; icon: string }> = {
  open: { status: "in_progress", label: "Start", icon: "i-lucide-play" },
  in_progress: { status: "closed", label: "Close", icon: "i-lucide-circle-check" },
  closed: { status: "open", label: "Reopen", icon: "i-lucide-rotate-ccw" },
};

export function nextStep(issue: Issue) {
  return nextSteps[issue.status];
}

// useIssueActions changes issues: their status, sharing, touching them up with the AI and deleting. updated gets the
// issue as it is afterwards, edit and remove are what the menu's Edit and Delete do.
export function useIssueActions(handlers: { updated: (issue: Issue) => void; edit: (issue: Issue) => void; remove: (issue: Issue) => void }) {
  const { run, pending } = useApiAction();
  const toast = useToast();
  const { ai, refresh: refreshProjects } = useProjects();

  // touchUp lets the AI touch up the issue's title, description and projects, saved right away. The description as it
  // was written is kept, restoreOriginal puts it back.
  const { run: runAI, pending: touchingUp } = useApiAction();
  async function touchUp(issue: Issue) {
    const updated = await runAI(() => $fetch<Issue & { changed: boolean }>(`/api/issues/${issue.id}/touch-up`, { method: "POST" }));
    if (updated) {
      handlers.updated({ ...issue, ...updated });
      refreshProjects();
      toast.add({
        title: updated.changed ? `#${issue.id} touched up` : "Nothing to touch up",
        description: updated.changed ? "The original description is kept on its page." : "The AI found it fine as it is.",
        color: "success",
        icon: "i-lucide-sparkles",
      });
    }
  }

  async function restoreOriginal(issue: Issue) {
    const updated = await runAI(() => $fetch<Issue>(`/api/issues/${issue.id}/restore-description`, { method: "POST" }), "The original text is back");
    if (updated) {
      handlers.updated({ ...issue, ...updated });
    }
  }

  async function setStatus(issue: Issue, status: IssueStatus) {
    const updated = await run(() =>
      $fetch<Issue>(`/api/issues/${issue.id}`, { method: "PATCH", body: { title: issue.title, description: issue.description, status } }),
    );
    if (updated) {
      handlers.updated({ ...issue, ...updated });
    }
  }

  async function copyShareLink(issue: Issue) {
    await navigator.clipboard.writeText(`${window.location.origin}/shared/issues/${issue.share_code}`);
    toast.add({
      title: "Share link copied",
      description: "Anyone with it can see this issue, its comments and files.",
      color: "success",
      icon: "i-lucide-link",
    });
  }

  async function copyPreviewLink(link: string) {
    await navigator.clipboard.writeText(link);
    toast.add({
      title: "Preview link copied",
      description: "Anyone with it can try out the preview without logging in, until you stop sharing it.",
      color: "success",
      icon: "i-lucide-monitor-play",
    });
  }

  // sharePreview makes a link that lets people without a login into the issue's preview, and copies it.
  async function sharePreview(issue: Issue) {
    const share = await run(() => $fetch<PreviewShare>("/api/preview-shares", { method: "POST", body: { issue_id: issue.id, name: `#${issue.id} ${issue.title}` } }));
    if (share) {
      handlers.updated({ ...issue, preview_share: share });
      await copyPreviewLink(share.link);
    }
  }

  async function unsharePreview(issue: Issue) {
    const share = issue.preview_share;
    if (!share) {
      return;
    }
    const done = await run(() => $fetch(`/api/preview-shares/${share.id}`, { method: "DELETE" }).then(() => true), "The preview link doesn't work anymore");
    if (done) {
      handlers.updated({ ...issue, preview_share: undefined });
    }
  }

  async function share(issue: Issue) {
    const updated = await run(() => $fetch<Issue>(`/api/issues/${issue.id}/share`, { method: "PUT" }));
    if (updated) {
      handlers.updated({ ...issue, ...updated });
      await copyShareLink(updated);
    }
  }

  async function unshare(issue: Issue) {
    const updated = await run(() => $fetch<Issue>(`/api/issues/${issue.id}/share`, { method: "DELETE" }), "The share link doesn't work anymore");
    if (updated) {
      handlers.updated({ ...issue, ...updated });
    }
  }

  // deleteIssue deletes an issue for good, with its comments and files. It returns whether it worked.
  async function deleteIssue(issue: Issue): Promise<boolean> {
    return !!(await run(() => $fetch(`/api/issues/${issue.id}`, { method: "DELETE" }).then(() => true), "Issue deleted"));
  }

  // menuItems are the issue's ⋯ menu: the statuses its main button doesn't offer, sharing, editing and deleting.
  function menuItems(issue: Issue): DropdownMenuItem[][] {
    const next = nextStep(issue).status;
    const shareItems: DropdownMenuItem[] = issue.share_code
      ? [
          { label: "Copy share link", icon: "i-lucide-link", onSelect: () => copyShareLink(issue) },
          { label: "Stop sharing", icon: "i-lucide-link-2-off", onSelect: () => unshare(issue) },
        ]
      : [{ label: "Share with a link", icon: "i-lucide-link", onSelect: () => share(issue) }];
    const previewItems: DropdownMenuItem[] = !issue.preview_url
      ? []
      : issue.preview_share
        ? [
            { label: "Copy preview link for guests", icon: "i-lucide-monitor-play", onSelect: () => copyPreviewLink(issue.preview_share!.link) },
            { label: "Stop sharing the preview", icon: "i-lucide-monitor-off", onSelect: () => unsharePreview(issue) },
          ]
        : [{ label: "Share the preview", icon: "i-lucide-monitor-play", onSelect: () => sharePreview(issue) }];
    const aiItems: DropdownMenuItem[] = ai.value ? [{ label: "Touch up with AI", icon: "i-lucide-sparkles", onSelect: () => touchUp(issue) }] : [];
    return [
      issueStatuses
        .filter((s) => s.value !== issue.status && s.value !== next)
        .map((s) => ({ label: `Mark ${s.label.toLowerCase()}`, icon: s.icon, onSelect: () => setStatus(issue, s.value) })),
      aiItems,
      shareItems,
      previewItems,
      [
        { label: "Edit", icon: "i-lucide-pencil", onSelect: () => handlers.edit(issue) },
        { label: "Delete", icon: "i-lucide-trash-2", color: "error", onSelect: () => handlers.remove(issue) },
      ],
    ];
  }

  return { pending, setStatus, deleteIssue, menuItems, ai, touchUp, touchingUp, restoreOriginal };
}
