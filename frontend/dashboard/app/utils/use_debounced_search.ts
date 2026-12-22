import { useEffect, useState } from "react";

// Wait this long after the last keystroke before searching.
export const SEARCH_DEBOUNCE_MS = 500;

export function useDebouncedSearch(search: string): string {
  const [debouncedSearch, setDebouncedSearch] = useState(search);
  useEffect(() => {
    const timer = setTimeout(
      () => setDebouncedSearch(search),
      SEARCH_DEBOUNCE_MS,
    );
    return () => clearTimeout(timer);
  }, [search]);
  return debouncedSearch;
}
