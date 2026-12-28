// projectHue is a project's colour as a hue from 0 to 359, from the FNV-1a hash of its lowercased name. The bot computes
// the same in internal/issues (ProjectHue), so a project has the same colour on the website and in Discord.
export function projectHue(project: string): number {
  let hash = 2166136261;
  for (const byte of new TextEncoder().encode(project.toLowerCase())) {
    hash ^= byte;
    hash = Math.imul(hash, 16777619) >>> 0;
  }
  return hash % 360;
}

// projectStyle colours a project's badge, see .project-badge in main.css.
export function projectStyle(project: string): Record<string, string> {
  return { "--project-hue": String(projectHue(project)) };
}
