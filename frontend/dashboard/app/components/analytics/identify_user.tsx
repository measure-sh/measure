"use client";

import { useEffect } from "react";
import posthog from "posthog-js";
import { usePostHogReady } from "@/app/context/posthog";
import { useSessionQuery } from "@/app/query/hooks";
import { determineAcquisitionSource } from "@/app/utils/analytics/acquisition";
import { getStoredGCLID } from "@/app/utils/analytics/attribution";
import { getUTMState } from "@/app/utils/analytics/utm";

function buildSetOnce(email: string) {
  const utm = getUTMState();
  const acquisition = determineAcquisitionSource({
    utm_source: utm?.first_touch_utm_source,
    utm_medium: utm?.first_touch_utm_medium,
    utm_campaign: utm?.first_touch_utm_campaign,
    referrer_domain: utm?.referrer_domain,
    gclid: getStoredGCLID(),
  });
  const atIdx = email.indexOf("@");
  return {
    first_touch_utm_source: utm?.first_touch_utm_source,
    first_touch_utm_medium: utm?.first_touch_utm_medium,
    first_touch_utm_campaign: utm?.first_touch_utm_campaign,
    last_touch_utm_source: utm?.last_touch_utm_source,
    last_touch_utm_medium: utm?.last_touch_utm_medium,
    referrer_domain: utm?.referrer_domain,
    signup_acquisition_source: acquisition.source,
    signup_is_inbound: acquisition.is_inbound,
    email_domain: atIdx >= 0 ? email.slice(atIdx + 1) : undefined,
  };
}

/**
 * Identifies the signed-in user once per browser after PostHog is opted in.
 * Gated on the provider ready signal: child effects run before the provider
 * inits PostHog so an early identify is dropped.
 */
export function IdentifyUser() {
  const ready = usePostHogReady();
  const { data: session } = useSessionQuery();
  const userId = session?.user.id;

  useEffect(() => {
    if (!ready || !session || posthog.get_distinct_id() === session.user.id) {
      return;
    }
    const email = session.user.email ?? "";
    posthog.identify(
      session.user.id,
      { email, name: session.user.name },
      buildSetOnce(email),
    );
  }, [ready, userId]);

  return null;
}
