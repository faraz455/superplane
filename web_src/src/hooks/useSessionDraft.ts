import { useCallback, useState } from "react";

const DRAFT_KEY_PREFIX = "superplane:draft:";

/**
 * State for unsent input. The value stays in this browser tab, so it is still
 * there after a dialog closes or the page reloads. An empty key keeps the value
 * in memory only. Call `forget` after a submit.
 */
export function useSessionDraft<T>(key: string, initial: T) {
  const [stored, setStored] = useState(() => ({ key, value: readDraft(key, initial) }));
  let current = stored;
  if (stored.key !== key) {
    current = { key, value: readDraft(key, initial) };
    setStored(current);
  }

  const setValue = useCallback(
    (value: T) => {
      writeDraft(key, value);
      setStored({ key, value });
    },
    [key],
  );
  const forget = useCallback(() => writeDraft(key, ""), [key]);

  return [current.value, setValue, forget] as const;
}

/** The dialogs with and without Planning share this text. Without a workspace there is no key. */
export function newTaskDraftKey(field: "title" | "description", organizationId?: string, factoryId?: string): string {
  return organizationId && factoryId ? `new-task:${organizationId}:${factoryId}:${field}` : "";
}

function readDraft<T>(key: string, initial: T): T {
  if (!key) {
    return initial;
  }
  try {
    const raw = window.sessionStorage.getItem(DRAFT_KEY_PREFIX + key);
    const value: unknown = raw === null ? initial : JSON.parse(raw);
    return typeof value === typeof initial ? (value as T) : initial;
  } catch {
    return initial;
  }
}

function writeDraft(key: string, value: unknown) {
  if (!key) {
    return;
  }
  try {
    if (value === "") {
      window.sessionStorage.removeItem(DRAFT_KEY_PREFIX + key);
      return;
    }
    window.sessionStorage.setItem(DRAFT_KEY_PREFIX + key, JSON.stringify(value));
  } catch {
    // The value stays in memory when storage is full or not available.
  }
}
