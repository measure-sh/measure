import type { App } from "@/app/api/api_calls";

export function appPlatform(apps: App[], appId: string): string | undefined {
  return apps.find((app) => app.id === appId)?.os_names?.join(",");
}
