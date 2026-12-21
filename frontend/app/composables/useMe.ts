import type { Me } from "~/utils/types";

// useMe is who is logged in, loaded once by the auth middleware.
export function useMe() {
  return useState<Me | null>("me", () => null);
}
