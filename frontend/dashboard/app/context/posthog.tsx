"use client";

import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import { useConsent } from "c15t/next";
import posthog from "posthog-js";
import { PostHogProvider as PHProvider } from "posthog-js/react";
import { isCloud } from "../utils/env_utils";

const createNoopPostHog = () =>
  ({
    opt_in_capturing: () => {},
    opt_out_capturing: () => {},
    init: () => {},
    capture: () => {},
  }) as unknown as typeof posthog;

const PostHogReadyContext = createContext(false);

/**
 * True once the provider has initialised PostHog & opted in to capturing.
 * Child effects run before the provider's init/opt-in effect, so identify
 * calls must wait on this instead of reading consent directly.
 */
export function usePostHogReady(): boolean {
  return useContext(PostHogReadyContext);
}

export function PostHogProvider({
  children,
  proxyPath,
}: {
  children: React.ReactNode;
  /**
   * Optional reverse-proxy path (e.g. "/yrtmlt") that routes PostHog traffic
   * through your own domain, bypassing ad-blockers. When set, it is used as
   * `api_host` and `ui_host` is set to "https://us.posthog.com" so the PostHog
   * UI still resolves correctly. When omitted, `api_host` falls back to the
   * `NEXT_PUBLIC_POSTHOG_HOST` env var (or the default PostHog ingestion URL).
   */
  proxyPath?: string;
}) {
  const apiKey = process.env.NEXT_PUBLIC_POSTHOG_API_KEY;
  const host =
    process.env.NEXT_PUBLIC_POSTHOG_HOST || "https://us.i.posthog.com";
  const measurementGranted = useConsent("measurement");

  const shouldInit = isCloud() && !!apiKey;
  const initializedRef = useRef(false);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    if (!shouldInit) {
      return;
    }
    if (!initializedRef.current) {
      posthog.init(apiKey as string, {
        api_host: proxyPath ?? host,
        ...(proxyPath && { ui_host: "https://us.posthog.com" }),
        person_profiles: "identified_only",
        defaults: "2026-06-25",
        cookieless_mode: "on_reject",
      });
      // Stay opted out until c15t resolves measurement consent below; with
      // cookieless_mode "on_reject" this keeps capture cookieless meanwhile.
      posthog.opt_out_capturing();
      initializedRef.current = true;
    }
    // Apply measurement consent on init and whenever it changes.
    if (measurementGranted) {
      posthog.opt_in_capturing();
    } else {
      posthog.opt_out_capturing();
    }
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setReady(measurementGranted);
  }, [shouldInit, measurementGranted, apiKey, host, proxyPath]);

  const client = useMemo(
    () => (shouldInit ? posthog : createNoopPostHog()),
    [shouldInit],
  );

  return (
    <PHProvider client={client}>
      <PostHogReadyContext.Provider value={ready}>
        {children}
      </PostHogReadyContext.Provider>
    </PHProvider>
  );
}
