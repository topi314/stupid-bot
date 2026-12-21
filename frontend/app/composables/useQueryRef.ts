// Changes to several query refs at once, like clearing all filters, go into the URL together. Separate router.replace
// calls would each start from the old URL and undo each other.
let pending: Record<string, string | undefined> | null = null;

// useQueryRef is a ref kept in the page's URL as ?name=value, so filtered pages can be linked to and survive a reload.
// The default value is left out of the URL.
export function useQueryRef<T extends string>(name: string, fallback: T) {
  const route = useRoute();
  const router = useRouter();
  const initial = route.query[name];
  const value = ref<T>((typeof initial === "string" && initial ? initial : fallback) as T);

  watch(value, (current) => {
    if (!pending) {
      pending = {};
      nextTick(() => {
        const query: Record<string, string> = {};
        for (const [key, value] of Object.entries(route.query)) {
          if (typeof value === "string") {
            query[key] = value;
          }
        }
        for (const [key, value] of Object.entries(pending ?? {})) {
          if (value === undefined) {
            delete query[key];
          } else {
            query[key] = value;
          }
        }
        pending = null;
        router.replace({ query });
      });
    }
    pending[name] = current === fallback || current === "" ? undefined : current;
  });

  return value;
}
