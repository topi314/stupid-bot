import type { IssueAI, ProjectsResponse } from "~/utils/types";

// useProjects is the projects and labels issues have, for picking them, and whether the AI is set up.
export function useProjects() {
  const { data, refresh } = useFetch<ProjectsResponse>("/api/projects", { key: "projects", lazy: true, server: false });
  const projects = computed(() => data.value?.projects ?? []);
  const labels = computed(() => data.value?.labels ?? []);
  const ai = computed(() => data.value?.ai ?? false);
  return { projects, labels, ai, refresh };
}

// addTag adds a project or label to a list unless it has it already, ignoring case.
export function addTag(list: string[], project: string): string[] {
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
