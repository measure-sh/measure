export function errorGroupTitle(fileName: string, methodName: string): string {
  const file = fileName !== "" ? fileName : "unknown_file";
  const method = methodName !== "" ? methodName : "unknown_method";
  const complete = method.endsWith(")") || method.endsWith("]");
  return `${file}: ${method}${complete ? "" : "()"}`;
}

export function errorGroupPath(
  teamId: string,
  appId: string,
  errorGroupId: string,
): string {
  return `/${teamId}/errors/${appId}/${errorGroupId}`;
}
