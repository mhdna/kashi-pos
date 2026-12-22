import { computed, ref } from "vue";

/**
 * The Manager page and what opens from it. The manager password is typed once
 * on the Manager page (checked by the server, VerifyManagerPassword) and is
 * then kept in memory, only while the screen stays on these pages: the feed
 * sends it with every page it loads, and the Sales page opens without being
 * asked again. Going anywhere else forgets it (see router/index.ts).
 */
export const MANAGER_PATHS = ["/manager", "/salespersons"];

const password = ref<string | null>(null);

export function openManagerSession(typed: string) {
  password.value = typed;
}

export function closeManagerSession() {
  password.value = null;
}

/** Closes the session unless `path` is one of the manager's own pages. */
export function managerSessionLeft(path: string) {
  if (!MANAGER_PATHS.includes(path)) closeManagerSession();
}

export function managerSessionOpen() {
  return password.value !== null;
}

export function useManagerSession() {
  return {
    open: computed(() => password.value !== null),
    password: computed(() => password.value ?? ""),
  };
}
