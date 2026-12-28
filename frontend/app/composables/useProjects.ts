import type { IssueAI, IssueSuggestion, ProjectsResponse } from "~/utils/types";

// useProjects is the projects issues have, for picking them, and whether the AI can suggest titles and projects.
export function useProjects() {
  const { data, refresh } = useFetch<ProjectsResponse>("/api/projects", { key: "projects", lazy: true, server: false });
  const projects = computed(() => data.value?.projects ?? []);
  const suggestions = computed(() => data.value?.suggestions ?? false);

  const { run, pending: suggesting } = useApiAction();
  // suggest asks the AI for an issue's title and projects. Nothing is saved, it returns undefined when it failed.
  async function suggest(title: string, description: string): Promise<IssueSuggestion | undefined> {
    return (await run(() => $fetch<IssueSuggestion>("/api/issues/suggest", { method: "POST", body: { title, description } }))) ?? undefined;
  }

  return { projects, suggestions, refresh, suggest, suggesting };
}

// addProject adds a project to a list unless it has it already, ignoring case.
export function addProject(list: string[], project: string): string[] {
  const cleaned = project.trim().replace(/^#/, "");
  if (!cleaned || list.some((existing) => existing.toLowerCase() === cleaned.toLowerCase())) {
    return list;
  }
  return [...list, cleaned];
}

// aiSummary says what the AI did to a new issue, or nothing when it didn't do anything.
export function aiSummary(ai: IssueAI | undefined): string {
  if (!ai) {
    return "";
  }
  if (ai.failed) {
    return "The AI couldn't look at it this time.";
  }
  const did = [
    ai.named && "named it",
    ai.tagged && "picked its projects",
    ai.touched_up && "touched up the description, the original is kept",
  ].filter((part): part is string => !!part);
  if (!did.length) {
    return "";
  }
  const last = did.pop()!;
  return `The AI ${did.length ? `${did.join(", ")} and ${last}` : last}.`;
}
