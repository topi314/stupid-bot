import type { DropdownMenuItem } from "@nuxt/ui";
import type { Issue, IssueStatus } from "~/utils/types";

// The next step for an issue, which its main button suggests: open → in progress → closed, and closed issues reopen.
const nextSteps: Record<IssueStatus, { status: IssueStatus; label: string; icon: string }> = {
  open: { status: "in_progress", label: "Start", icon: "i-lucide-play" },
  in_progress: { status: "closed", label: "Close", icon: "i-lucide-circle-check" },
  closed: { status: "open", label: "Reopen", icon: "i-lucide-rotate-ccw" },
};

export function nextStep(issue: Issue) {
  return nextSteps[issue.status];
}

// useIssueActions changes issues: their status, sharing and deleting. updated gets the issue as it is afterwards, edit
// and remove are what the menu's Edit and Delete do.
export function useIssueActions(handlers: { updated: (issue: Issue) => void; edit: (issue: Issue) => void; remove: (issue: Issue) => void }) {
  const { run, pending } = useApiAction();
  const toast = useToast();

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
    return [
      issueStatuses
        .filter((s) => s.value !== issue.status && s.value !== next)
        .map((s) => ({ label: `Mark ${s.label.toLowerCase()}`, icon: s.icon, onSelect: () => setStatus(issue, s.value) })),
      shareItems,
      [
        { label: "Edit", icon: "i-lucide-pencil", onSelect: () => handlers.edit(issue) },
        { label: "Delete", icon: "i-lucide-trash-2", color: "error", onSelect: () => handlers.remove(issue) },
      ],
    ];
  }

  return { pending, setStatus, deleteIssue, menuItems };
}
