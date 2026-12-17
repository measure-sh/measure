import type { FilterKey } from "../../api/filter_types";

export function namedKey<Key extends FilterKey>(key: Key, typed: string): Key {
  return {
    ...key,
    name: `${key.name_prefix}${typed}`,
    label: `${key.label}: ${typed}`,
    name_prefix: undefined,
  };
}

// findKey returns a key by name, including names represented by a
// name-prefix key.
export function findKey<Key extends FilterKey>(
  keys: Key[],
  name: string,
): Key | undefined {
  const listed = keys.find((key) => key.name === name);
  if (listed !== undefined) {
    return listed;
  }
  const prefixed = keys.find(
    (key) =>
      key.name_prefix !== undefined &&
      name.length > key.name_prefix.length &&
      name.startsWith(key.name_prefix),
  );
  return (
    prefixed && namedKey(prefixed, name.slice(prefixed.name_prefix!.length))
  );
}
