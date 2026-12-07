"use client";

import { validateInvitesFromServer } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import { fetchCurrentSession, type Session } from "@/app/query/hooks";
import { useMeasureStoreRegistry } from "@/app/stores/provider";
import { resetAllStores } from "@/app/stores/reset_all";
import { useQueryClient } from "@tanstack/react-query";
import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { use, useEffect, useState } from "react";
import { isCloud } from "@/app/utils/env_utils";
import { underlineLinkStyle } from "@/app/utils/shared_styles";
import GitHubSignIn from "./github-sign-in";
import GoogleSignIn from "./google-sign-in";
import Messages from "./messages";

export default function Login(props: {
  searchParams: Promise<{ [key: string]: string | string[] | undefined }>;
}) {
  const searchParams = use(props.searchParams);
  const error = searchParams["error"];
  const message = searchParams["message"];
  const inviteId = searchParams["inviteId"];
  const [session, setSession] = useState<Session | null>(null);
  const home = session ? `/${session.user.own_team_id}/overview` : "";
  const [loading, setLoading] = useState(true);
  const [inviteInvalid, setInviteInvalid] = useState(false);
  const router = useRouter();

  useEffect(() => {
    if (!inviteId) {
      return;
    }
    const validateInvite = async () => {
      try {
        await validateInvitesFromServer(inviteId as string);
        setInviteInvalid(false);
      } catch (e) {
        // Only a rejection from the server shows that the invite is bad. A
        // failure with no verdict leaves the invite unjudged, so a bad
        // connection does not tell the user that the link is invalid.
        if (e instanceof ApiError) {
          setInviteInvalid(true);
        }
      }
    };
    validateInvite();
  }, [inviteId]);

  const registry = useMeasureStoreRegistry();
  const queryClient = useQueryClient();

  useEffect(() => {
    // Clear any leftover state from a previous user so the next sign-in starts fresh
    resetAllStores(registry, queryClient);
  }, []);

  useEffect(() => {
    if (session) {
      router.replace(`/${session.user.own_team_id}/overview`);
      return;
    }

    const getSession = async () => {
      const session = await fetchCurrentSession();
      if (session) {
        setSession(session);
      }
      setLoading(false);
    };
    getSession();
  }, [session]);

  return (
    <div className="min-h-screen flex flex-col items-center justify-center px-4 sm:px-6 lg:px-8 bg-background text-foreground">
      {/* a fixed max-width is best as the google sign-in button has a width constraint */}
      <div className="w-full space-y-6" style={{ width: "400px" }}>
        <div className="flex justify-center pb-4">
          <Image
            src="/images/measure_logo_horizontal_black.svg"
            width={200}
            height={80}
            alt={"Measure logo"}
            className="dark:hidden"
          />
          <Image
            src="/images/measure_logo_horizontal_white.svg"
            width={200}
            height={80}
            alt={"Measure logo"}
            className="hidden dark:block"
          />
        </div>

        {loading && <p className="font-body text-center">Loading...</p>}
        {home && <p className="font-body text-center">Logging in...</p>}
        {!loading && !session && !error && !message && <GoogleSignIn />}
      </div>
      <div className="my-6 place-content-end" style={{ width: "400px" }}>
        {!loading && !session && !error && !message && <GitHubSignIn />}
      </div>
      {/* Cloud only: self-hosted deployments aren't bound by these terms. */}
      {isCloud() && (
        <p className="font-body text-center text-sm text-muted-foreground max-w-100">
          By continuing, you agree to our{" "}
          <Link href="/terms-of-service" className={underlineLinkStyle}>
            Terms of Service
          </Link>{" "}
          and{" "}
          <Link href="/privacy-policy" className={underlineLinkStyle}>
            Privacy Policy
          </Link>
          .
        </p>
      )}
      {inviteInvalid && (
        <p className="font-display text-center text-sm p-2 my-4 text-red-600">
          Invalid or expired invite link.
        </p>
      )}
      <Messages />
    </div>
  );
}
