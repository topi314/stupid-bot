// useRefreshNames reads the names of your servers again, with the Discord token from your login, and looks up all
// other names again too. The bot can't look up servers itself, since it isn't in them.
export function useRefreshNames() {
  const { run, pending } = useApiAction();

  async function refreshNames(): Promise<boolean> {
    const result = await run(() => $fetch<{ servers: number }>("/api/names/refresh", { method: "POST" }));
    if (result) {
      useToast().add({ title: `Refreshed the names of ${result.servers} servers`, color: "success", icon: "i-lucide-check" });
    }
    return !!result;
  }

  return { refreshNames, pending };
}
